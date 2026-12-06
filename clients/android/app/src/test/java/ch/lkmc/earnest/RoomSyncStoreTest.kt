package ch.lkmc.earnest

import android.content.Context
import androidx.room.Room
import androidx.test.core.app.ApplicationProvider
import ch.lkmc.earnest.core.*
import ch.lkmc.earnest.db.AppDatabase
import ch.lkmc.earnest.db.SyncSnapshotEntity
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonPrimitive
import org.junit.Assert.*
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.SQLiteMode

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
@SQLiteMode(SQLiteMode.Mode.NATIVE)
class RoomSyncStoreTest {
    @Test fun oversizedSnapshotSurvivesDatabaseReopen() {
        val context = ApplicationProvider.getApplicationContext<Context>()
        val name = "oversized-snapshot.db"
        fun open() = Room.databaseBuilder(context, AppDatabase::class.java, name).allowMainThreadQueries().build()
        val snapshot = oversizedSnapshot()
        var db = open()
        try {
            RoomSyncStore(db).apply { save(snapshot); flush() }
            db.close()
            db = open()
            assertEquals(snapshot, RoomSyncStore(db).load())
            assertEquals(1L, RoomSyncStore(db).version())
        } finally {
            db.close()
            context.deleteDatabase(name)
        }
    }

    @Test fun existingOversizedRowRestoresPendingActionsWithoutResettingVersion() {
        val context = ApplicationProvider.getApplicationContext<Context>()
        val db = Room.inMemoryDatabaseBuilder(context, AppDatabase::class.java).allowMainThreadQueries().build()
        try {
            val snapshot = oversizedSnapshot()
            val encoded = Json.encodeToString(SyncSnapshot.serializer(), snapshot)
            assertTrue("fixture must exceed Android's usual 2 MiB CursorWindow", encoded.toByteArray().size > 4 * 1024 * 1024)
            // Seed the exact single-row format written by older app versions.
            db.snapshot().save(SyncSnapshotEntity(json = encoded, version = 41, format = SyncSnapshotEntity.FORMAT_WHOLE))
            val store = RoomSyncStore(db)
            assertEquals(snapshot, store.load())
            assertEquals(41L, store.version())
            // The first load split the document into rows without bumping the version.
            assertEquals(SyncSnapshotEntity.FORMAT_ROWS, db.snapshot().header()?.format)
            assertEquals(5000L, count(db, "sync_entries"))
            assertEquals(3L, count(db, "sync_states"))
            assertEquals(snapshot, RoomSyncStore(db).load())
            val next = snapshot.copy(cursor = Revision("g1", 43))
            store.save(next)
            store.flush()
            assertEquals(next, RoomSyncStore(db).load())
            assertEquals(42L, store.version())
            // A smaller replacement must not retain rows from the old snapshot.
            val smaller = snapshot.copy(entries = emptyList())
            store.save(smaller)
            store.flush()
            assertEquals(smaller, RoomSyncStore(db).load())
            assertEquals(43L, store.version())
            assertEquals(0L, count(db, "sync_entries"))
        } finally {
            db.close()
        }
    }

    @Test fun snapshotRowsAndVersionAreReadInOneTransaction() {
        val context = ApplicationProvider.getApplicationContext<Context>()
        val transactions = mutableListOf<Boolean>()
        lateinit var db: AppDatabase
        db = Room.inMemoryDatabaseBuilder(context, AppDatabase::class.java)
            .allowMainThreadQueries()
            .setQueryCallback({ sql, _ ->
                if (sql.startsWith("SELECT") && sql.contains("sync_")) transactions += db.inTransaction()
            }, { it.run() })
            .build()
        try {
            // A long offline outbox makes the meta row itself span several chunks.
            val outbox = List(4000) { index ->
                Pending(write = StateWrite("offline-$index", 1, index + 1L, "seen", JsonPrimitive("seen"), Revision("g1", 0), "2026-11-03T00:00:00Z", "explicit"))
            }
            val snapshot = oversizedSnapshot().copy(outbox = outbox)
            RoomSyncStore(db).apply { save(snapshot); flush() }
            transactions.clear()
            assertEquals(snapshot, RoomSyncStore(db).load())
            assertTrue("expected several chunk and page queries, got ${transactions.size}", transactions.size > 8)
            assertTrue("a snapshot query escaped the read transaction", transactions.all { it })
        } finally {
            db.close()
        }
    }

    @Test fun markingOneArticleReadWritesOnlyWhatItChanges() {
        val context = ApplicationProvider.getApplicationContext<Context>()
        val db = Room.inMemoryDatabaseBuilder(context, AppDatabase::class.java).allowMainThreadQueries().build()
        try {
            val cursor = Revision("g1", 42)
            RoomSyncStore(db).apply { save(largeAccount(cursor)); flush() }
            val written = logSnapshotWrites(db)

            val engine = SyncEngine(RoomSyncStore(db))
            engine.queue(StateWrite("read-7", 1, 7, SyncEngine.REGISTER_SEEN, JsonPrimitive(SyncEngine.VALUE_SEEN), cursor, "2026-12-06T08:00:00Z", SyncEngine.KIND_EXPLICIT))
            engine.flush()
            val acknowledged = readState(7, rev = 43)
            engine.acknowledge(cursor.generation, listOf(Result("read-7", SyncEngine.STATUS_APPLIED, acknowledged, replay = false)))
            engine.flush()

            // Before the per-row store, each flush rewrote every cached article and state.
            val bytes = written()
            assertTrue("marking one article read wrote $bytes bytes", bytes in 1..8 * 1024)
            val reloaded = SyncEngine(RoomSyncStore(db))
            assertEquals(acknowledged, reloaded.snapshot().states.single { it.entryId == 7L })
            assertTrue(reloaded.snapshot().outbox.isEmpty())
            assertEquals(2000, reloaded.snapshot().entries.size)
        } finally {
            db.close()
        }
    }

    @Test fun rowsTheSnapshotNoLongerHoldsAreDeleted() {
        val context = ApplicationProvider.getApplicationContext<Context>()
        val db = Room.inMemoryDatabaseBuilder(context, AppDatabase::class.java).allowMainThreadQueries().build()
        try {
            val cursor = Revision("g1", 42)
            val mute = SyncObject(kind = River.MUTE, id = 5, rev = 1, raw = """{"id":5,"kind":"keyword","value":"sport"}""")
            val settings = SyncObject(kind = River.SETTINGS, id = 1, rev = 1, raw = """{"today_decay_days":2}""")
            val account = largeAccount(cursor).let { it.copy(objects = it.objects + mute + settings) }
            RoomSyncStore(db).apply { save(account); flush() }

            val engine = SyncEngine(RoomSyncStore(db))
            // A gone acknowledgement keeps the entry as deleted and drops its state.
            engine.queue(StateWrite("read-9", 1, 9, SyncEngine.REGISTER_SEEN, JsonPrimitive(SyncEngine.VALUE_SEEN), cursor, "2026-12-06T08:00:00Z", SyncEngine.KIND_EXPLICIT))
            engine.acknowledge(cursor.generation, listOf(Result("read-9", SyncEngine.STATUS_GONE, readState(9, rev = 43), replay = false)))
            // A fresh active set drops the mute.
            engine.replaceRiverResources(emptyList(), settings.copy(rev = 2))
            engine.flush()
            assertEquals(engine.snapshot(), RoomSyncStore(db).load())
            assertEquals(1999L, count(db, "sync_states"))
            assertEquals(2L, count(db, "sync_objects"))

            // A replacement with far fewer articles, as after a bootstrap, deletes the rest.
            val store = RoomSyncStore(db)
            val loaded = store.load()
            val smaller = loaded.copy(entries = loaded.entries.take(10), states = emptyList())
            store.save(smaller)
            store.flush()
            assertEquals(smaller, RoomSyncStore(db).load())
            assertEquals(10L, count(db, "sync_entries"))
            assertEquals(0L, count(db, "sync_states"))
        } finally {
            db.close()
        }
    }

    @Test fun anArticleTooLargeForACursorWindowStillLoads() {
        val context = ApplicationProvider.getApplicationContext<Context>()
        val db = Room.inMemoryDatabaseBuilder(context, AppDatabase::class.java).allowMainThreadQueries().build()
        try {
            // Feeds may be 20 MiB and titles are not capped; the title is also stored again in raw.
            val title = "日本語 🐟 é ".repeat(300_000)
            val huge = CachedEntry(id = 2, seq = 2, title = title, raw = """{"title":"$title"}""")
            val object_ = SyncObject(kind = SyncEngine.OBJECT_ANNOTATION, id = 4, rev = 1, raw = title)
            val snapshot = SyncSnapshot(
                cursor = Revision("g1", 42),
                entries = listOf(CachedEntry(id = 1, seq = 1), huge, CachedEntry(id = 3, seq = 3)),
                states = listOf(readState(2, rev = 1)),
                objects = listOf(object_),
            )
            assertTrue("fixture must exceed Android's usual 2 MiB CursorWindow", huge.raw.toByteArray().size > 4 * 1024 * 1024)
            RoomSyncStore(db).apply { save(snapshot); flush() }
            assertEquals(snapshot, RoomSyncStore(db).load())
        } finally {
            db.close()
        }
    }

    @Test fun aPageLargerThanACursorWindowLoadsEveryRow() {
        val context = ApplicationProvider.getApplicationContext<Context>()
        val db = Room.inMemoryDatabaseBuilder(context, AppDatabase::class.java).allowMainThreadQueries().build()
        try {
            // Each row fits a window, but a page of them is about 6 MB.
            val snapshot = SyncSnapshot(
                cursor = Revision("g1", 42),
                entries = List(1500) { index -> CachedEntry(id = index + 1L, seq = index + 1L, raw = "x".repeat(4096)) },
            )
            RoomSyncStore(db).apply { save(snapshot); flush() }
            assertEquals(snapshot, RoomSyncStore(db).load())
        } finally {
            db.close()
        }
    }

    @Test fun aStoreBehindAnotherWriterRewritesEverythingItHolds() {
        val context = ApplicationProvider.getApplicationContext<Context>()
        val db = Room.inMemoryDatabaseBuilder(context, AppDatabase::class.java).allowMainThreadQueries().build()
        try {
            val cursor = Revision("g1", 42)
            RoomSyncStore(db).apply { save(largeAccount(cursor)); flush() }
            val foreground = SyncEngine(RoomSyncStore(db))
            val background = SyncEngine(RoomSyncStore(db))
            background.mergeEntry(CachedEntry(id = 5000, seq = 5000, rev = 1))
            background.flush()
            assertEquals(2L, RoomSyncStore(db).version())

            // The foreground store's baseline predates that write, so a diff
            // against it would keep entry 5000 without either store holding it.
            foreground.queue(StateWrite("read-3", 1, 3, SyncEngine.REGISTER_SEEN, JsonPrimitive(SyncEngine.VALUE_SEEN), cursor, "2026-12-06T08:00:00Z", SyncEngine.KIND_EXPLICIT))
            foreground.flush()
            assertEquals(foreground.snapshot(), RoomSyncStore(db).load())
            assertEquals(3L, RoomSyncStore(db).version())
            assertEquals(2000L, count(db, "sync_entries"))
        } finally {
            db.close()
        }
    }

    // AppDatabase.get forbids main-thread queries, as in the app.
    @Test fun aVersionThreeDatabaseUpgradesAndSplitsItsSnapshotOnFirstLoad() = runBlocking(Dispatchers.IO) {
        val context = ApplicationProvider.getApplicationContext<Context>()
        val key = "e".repeat(64)
        val name = "earnest-$key.db"
        val snapshot = oversizedSnapshot()
        context.openOrCreateDatabase(name, Context.MODE_PRIVATE, null).use { old ->
            old.execSQL("CREATE TABLE sync_snapshot (id INTEGER PRIMARY KEY NOT NULL, json TEXT NOT NULL, version INTEGER NOT NULL DEFAULT 0)")
            old.execSQL("CREATE TABLE contents (entryId INTEGER PRIMARY KEY NOT NULL, html TEXT NOT NULL, text TEXT NOT NULL, sanitizer_version INTEGER NOT NULL, source TEXT NOT NULL, updated_at INTEGER NOT NULL, last_used_at INTEGER NOT NULL DEFAULT 0)")
            old.execSQL("CREATE TABLE briefs (principalId INTEGER PRIMARY KEY NOT NULL, value TEXT NOT NULL, rev INTEGER NOT NULL)")
            old.execSQL("INSERT INTO sync_snapshot VALUES (1, ?, 17)", arrayOf<Any>(Json.encodeToString(SyncSnapshot.serializer(), snapshot)))
            old.version = 3
        }
        val db = AppDatabase.get(context, key)
        try {
            val store = RoomSyncStore(db)
            assertEquals(17L, store.version())
            assertEquals(snapshot, store.load())
            assertEquals(SyncSnapshotEntity.FORMAT_ROWS, db.snapshot().header()?.format)
            assertEquals(17L, store.version())
            assertEquals(3L, count(db, "sync_states"))
            assertEquals(snapshot, RoomSyncStore(db).load())

            // The unsent action survives the upgrade and still flushes incrementally.
            val engine = SyncEngine(RoomSyncStore(db))
            assertEquals(snapshot.outbox, engine.snapshot().outbox)
            engine.markInFlight("offline-later")
            engine.flush()
            assertTrue(RoomSyncStore(db).load().outbox.single().inFlight)
            assertEquals(18L, store.version())
        } finally {
            db.close()
            context.deleteDatabase(name)
        }
    }

    /** About 2 MB: 2,000 articles with their server projections and states. */
    private fun largeAccount(cursor: Revision) = SyncSnapshot(
        cursor = cursor,
        entries = List(2000) { index ->
            val id = index + 1L
            CachedEntry(id = id, subscriptionId = 3, seq = id, firstSeenAt = "2026-12-01T00:00:00Z", title = "Article $id",
                url = "https://example.com/articles/$id", rev = 1, raw = """{"id":$id,"blurb":"${"Lorem ipsum ".repeat(50)}"}""")
        },
        states = List(2000) { index -> readState(index + 1L, rev = 1, value = SyncEngine.VALUE_UNSEEN) },
        objects = listOf(SyncObject(kind = SyncEngine.OBJECT_SUBSCRIPTION, id = 3, name = "Example", rev = 1, raw = """{"id":3,"title":"Example"}""")),
    )

    private fun readState(entryId: Long, rev: Long, value: String = SyncEngine.VALUE_SEEN): State {
        fun register(value: kotlinx.serialization.json.JsonElement) = Register(value, rev, "2026-12-06T08:00:00Z", 1, "android")
        return State(1, entryId, register(JsonPrimitive(value)), register(JsonPrimitive(SyncEngine.VALUE_NONE)), register(JsonPrimitive(false)), rev)
    }

    private fun count(db: AppDatabase, table: String): Long =
        db.openHelper.readableDatabase.query("SELECT COUNT(*) FROM $table").use { it.moveToFirst(); it.getLong(0) }

    /**
     * Logs the size of every row written to the snapshot tables from now on,
     * whatever their layout, and returns a reader for the total.
     */
    private fun logSnapshotWrites(db: AppDatabase): () -> Long {
        val sql = db.openHelper.writableDatabase
        sql.execSQL("CREATE TABLE write_log (bytes INTEGER NOT NULL)")
        val tables = sql.query("SELECT name FROM sqlite_master WHERE type = 'table' AND name LIKE 'sync\\_%' ESCAPE '\\'").use { cursor ->
            buildList { while (cursor.moveToNext()) add(cursor.getString(0)) }
        }
        assertTrue("no snapshot tables found", tables.isNotEmpty())
        for (table in tables) {
            for (event in listOf("INSERT", "UPDATE")) {
                sql.execSQL("CREATE TRIGGER log_${table}_$event AFTER $event ON $table BEGIN INSERT INTO write_log VALUES (length(CAST(NEW.json AS BLOB))); END")
            }
        }
        return { sql.query("SELECT COALESCE(SUM(bytes), 0) FROM write_log").use { it.moveToFirst(); it.getLong(0) } }
    }

    private fun oversizedSnapshot(): SyncSnapshot = SyncSnapshot(
        cursor = Revision("g1", 42),
        entries = List(5000) { index ->
            CachedEntry(id = index + 1L, seq = index + 1L, title = "日本語 🐟 e\u0301 ".repeat(50))
        },
        // Two principals' states for one entry exercise the composite state key.
        states = listOf(readState(2, rev = 41), readState(2, rev = 41).copy(principal = 7), readState(3, rev = 40)),
        objects = listOf(SyncObject(kind = River.SETTINGS, id = 1, rev = 42, raw = """{"today_decay_days":7}""")),
        positions = listOf(CachedPosition(principal = 1, view = "today", seq = 123, rev = 40)),
        outbox = listOf(Pending(write = StateWrite("offline-later", 1, 2, "shelf", JsonPrimitive("later"), Revision("g1", 0), "2026-11-03T00:00:00Z", "explicit"))),
    )

    @Test fun versionAdvancesOnlyWhenAFlushWrites() {
        val context = ApplicationProvider.getApplicationContext<Context>()
        val db = Room.inMemoryDatabaseBuilder(context, AppDatabase::class.java).allowMainThreadQueries().build()
        try {
            val store = RoomSyncStore(db)
            assertEquals(0, store.version())
            val snapshot = SyncSnapshot(Revision("g1", 0), outbox = listOf(Pending(write = StateWrite("op", 1, 2, "shelf", JsonPrimitive("later"), Revision("g1", 0), "2026-11-03T00:00:00Z", "explicit"))))
            store.save(snapshot)
            // save() only stages the document; the row is untouched until flush.
            assertEquals(0, store.version())
            store.flush()
            assertEquals(1, store.version())
            store.save(snapshot.copy(cursor = Revision("g1", 1)))
            assertEquals(1, store.version())
            store.flush()
            assertEquals(2, store.version())
            // Saving what is already stored writes nothing, so readers keep their engine.
            store.save(snapshot.copy(cursor = Revision("g1", 1)))
            store.flush()
            assertEquals(2, store.version())
        } finally {
            db.close()
        }
    }

    @Test fun failedReplacementPreservesCommittedOutbox() {
        val context = ApplicationProvider.getApplicationContext<Context>()
        val db = Room.inMemoryDatabaseBuilder(context, AppDatabase::class.java).allowMainThreadQueries().build()
        try {
            val store = RoomSyncStore(db)
            val pending = Pending(write = StateWrite("later", 1, 2, "shelf", JsonPrimitive("later"), Revision("g1", 0), "2026-11-03T00:00:00Z", "explicit"))
            val original = SyncSnapshot(Revision("g1", 0), entries = listOf(CachedEntry(id = 1, seq = 1)), outbox = listOf(pending))
            store.save(original)
            store.flush()
            val sql = db.openHelper.writableDatabase
            for (event in listOf("INSERT", "UPDATE")) {
                sql.execSQL("CREATE TRIGGER fail_snapshot_$event BEFORE $event ON sync_snapshot BEGIN SELECT RAISE(ABORT, 'simulated persistence failure'); END")
            }
            // The failing write comes after deleting entry 1, which must roll back too.
            val next = original.copy(cursor = Revision("g1", 1), entries = listOf(CachedEntry(id = 2, seq = 1)))
            store.save(next)
            try {
                store.flush()
                fail("replacement unexpectedly succeeded")
            } catch (_: android.database.sqlite.SQLiteException) {
                assertEquals(original, RoomSyncStore(db).load())
                assertEquals(1L, count(db, "sync_entries"))
            }
            // The failed flush kept its write and its baseline, so a retry stores it.
            listOf("INSERT", "UPDATE").forEach { sql.execSQL("DROP TRIGGER fail_snapshot_$it") }
            store.flush()
            assertEquals(next, RoomSyncStore(db).load())
            assertEquals(2L, store.version())
        } finally {
            db.close()
        }
    }
}
