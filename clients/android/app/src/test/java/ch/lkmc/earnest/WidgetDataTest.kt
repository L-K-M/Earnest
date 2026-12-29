package ch.lkmc.earnest

import android.content.Context
import androidx.room.Room
import androidx.test.core.app.ApplicationProvider
import ch.lkmc.earnest.core.CachedEntry
import ch.lkmc.earnest.core.Revision
import ch.lkmc.earnest.core.State
import ch.lkmc.earnest.core.StateWrite
import ch.lkmc.earnest.core.SyncEngine
import ch.lkmc.earnest.core.SyncSnapshot
import ch.lkmc.earnest.db.AppDatabase
import kotlinx.serialization.json.JsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.SQLiteMode

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
@SQLiteMode(SQLiteMode.Mode.NATIVE)
class WidgetDataTest {
    private val principal = 1L

    @Test fun headlinesComeFromTheStoredCache() {
        val context = ApplicationProvider.getApplicationContext<Context>()
        val db = Room.inMemoryDatabaseBuilder(context, AppDatabase::class.java).allowMainThreadQueries().build()
        try {
            val snapshot = SyncSnapshot(Revision("g1", 1), entries = listOf(entry(1, 1), entry(2, 2), entry(3, 3, deleted = true)))
            RoomSyncStore(db).apply { save(snapshot); flush() }
            assertEquals(listOf(2L, 1L), WidgetData.cachedHeadlines(db, principal).map { it.id })
        } finally {
            db.close()
        }
    }

    private fun entry(id: Long, seq: Long, deleted: Boolean = false) =
        CachedEntry(id = id, seq = seq, title = "Headline $id", deleted = deleted)

    private fun state(entryId: Long, seen: String, shelf: String = SyncEngine.VALUE_NONE): State {
        fun register(value: JsonPrimitive) = ch.lkmc.earnest.core.Register(value, 1, "2026-11-03T00:00:00Z", 1, "")
        return State(
            principal, entryId,
            register(JsonPrimitive(seen)),
            register(JsonPrimitive(shelf)),
            register(JsonPrimitive(false)),
            1,
        )
    }

    @Test fun newestLiveHeadlinesComeFirst() {
        val snapshot = SyncSnapshot(
            Revision("g1", 1),
            entries = listOf(entry(1, 1), entry(2, 2), entry(3, 3), entry(4, 4), entry(5, 5), entry(6, 6)),
        )
        assertEquals(listOf(6L, 5L, 4L, 3L, 2L), WidgetData.headlines(snapshot, principal).map { it.id })
    }

    @Test fun deletedEntriesAreSkipped() {
        val snapshot = SyncSnapshot(
            Revision("g1", 1),
            entries = listOf(
                entry(1, 1),
                entry(2, 2),
                entry(3, 3, deleted = true),
                entry(4, 4),
                entry(5, 5),
                entry(6, 6),
                entry(7, 7),
            ),
        )
        assertEquals(listOf(7L, 6L, 5L, 4L, 2L), WidgetData.headlines(snapshot, principal).map { it.id })
    }

    @Test fun fewerThanFiveReturnsEverything() {
        val snapshot = SyncSnapshot(Revision("g1", 1), entries = listOf(entry(1, 1), entry(2, 2)))
        assertEquals(listOf(2L, 1L), WidgetData.headlines(snapshot, principal).map { it.id })
    }

    @Test fun emptySnapshotReturnsNoHeadlines() {
        assertEquals(emptyList<CachedEntry>(), WidgetData.headlines(SyncSnapshot(Revision("g1", 1)), principal))
    }

    @Test fun readAndDoneEntriesAreExcluded() {
        val snapshot = SyncSnapshot(
            Revision("g1", 1),
            entries = (1L..6L).map { entry(it, it) },
            states = listOf(
                state(1, SyncEngine.VALUE_SEEN),
                state(2, SyncEngine.VALUE_UNSEEN, SyncEngine.VALUE_DONE),
                state(3, SyncEngine.VALUE_SEEN, SyncEngine.VALUE_DONE),
                state(4, SyncEngine.VALUE_UNSEEN, SyncEngine.VALUE_LATER),
            ),
        )
        // 1 is read, 2 and 3 are Done; 4 is unread on the Later shelf, which
        // still counts as unread. 5 and 6 have no state row, so they are unread.
        assertEquals(listOf(6L, 5L, 4L), WidgetData.headlines(snapshot, principal).map { it.id })
    }

    @Test fun aPendingOutboxWriteHidesItsEntry() {
        val snapshot = SyncSnapshot(
            Revision("g1", 1),
            entries = listOf(entry(1, 1), entry(2, 2)),
            outbox = listOf(
                ch.lkmc.earnest.core.Pending(
                    write = StateWrite(
                        opId = "done-2",
                        principal = principal,
                        entryId = 2,
                        register = SyncEngine.REGISTER_SHELF,
                        value = JsonPrimitive(SyncEngine.VALUE_DONE),
                        base = Revision("g1", 0),
                        occurredAt = "2026-11-03T00:00:00Z",
                        kind = SyncEngine.KIND_EXPLICIT,
                    ),
                ),
            ),
        )
        assertEquals(listOf(1L), WidgetData.headlines(snapshot, principal).map { it.id })
    }

    @Test fun aSignedOutDeviceShowsNoHeadlines() {
        val context = ApplicationProvider.getApplicationContext<Context>()
        Secrets(context).clearToken()
        val result = WidgetData.headlines(context)
        assertFalse(result.signedIn)
        assertTrue(result.entries.isEmpty())
    }

    @Test fun aSignedInAccountShowsItsOwnUnreadHeadlines() = kotlinx.coroutines.runBlocking(kotlinx.coroutines.Dispatchers.IO) {
        val context = ApplicationProvider.getApplicationContext<Context>()
        val identity = AccountIdentity("https://nas.test", 1, 1)
        val session = AuthenticatedSession(identity, "token")
        val db = AppDatabase.get(context, identity.cacheKey)
        RoomSyncStore(db).apply {
            save(SyncSnapshot(Revision("g1", 1), entries = listOf(entry(1, 1), entry(2, 2))))
            flush()
        }
        val result = WidgetData.headlines(session, db)
        assertTrue(result.signedIn)
        assertEquals(listOf(2L, 1L), result.entries.map { it.id })
        Unit
    }
}
