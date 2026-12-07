package ch.lkmc.earnest

import ch.lkmc.earnest.core.*
import kotlinx.serialization.json.JsonPrimitive
import org.junit.Assert.*
import org.junit.Test

class ReadingStateTest {
    private class Store(private var data: SyncSnapshot) : SyncStore {
        override fun load() = data
        override fun save(snapshot: SyncSnapshot) { data = snapshot }
    }
    private fun subscription(id: Long, cadence: String) = SyncObject("subscription", id, rev = 1,
        raw = """{"cadence":"$cadence","initial_since":"2026-01-01T00:00:00Z","initial_through_seq":0}""")
    private val entries = (1L..20L).map { CachedEntry(it, subscriptionId = 3, seq = it, firstSeenAt = java.time.Instant.now().toString()) }
    private fun state() = UiState(
        snapshot = SyncSnapshot(Revision("g1", 0), entries = entries, objects = listOf(subscription(3, "today"))),
        principalId = 1,
        cadences = mapOf(3L to "today"),
    )

    @Test fun coldRestoreDerivesCadencesWithoutNetwork() {
        val objects = listOf(
            subscription(3, "today"),
            subscription(4, "week"),
        )
        val engine = SyncEngine(Store(SyncSnapshot(Revision("g1", 0), entries = entries + CachedEntry(21, subscriptionId = 4, firstSeenAt = java.time.Instant.now().toString()), objects = objects)))
        val restored = restoredState(engine, 1)
        assertEquals(mapOf(3L to "today", 4L to "week"), restored.cadences)
        assertEquals(1, restored.snapshot.entries.count { restored.cadences[it.subscriptionId] == "week" })
    }

    @Test fun restoreIncludesEffectiveStateWithPendingWrites() {
        val subscription = subscription(3, "today")
        val engine = SyncEngine(Store(SyncSnapshot(Revision("g1", 0), entries = entries, objects = listOf(subscription))))
        engine.queue(StateWrite("seen", 1, 1, "seen", JsonPrimitive("seen"), Revision("g1", 0), "2026-11-03T00:00:00Z", "passive"))
        assertEquals(JsonPrimitive("seen"), restoredState(engine, 1).states.getValue(1).seen.value)
    }

    @Test fun shelvesKeepTheirOrderAndMayShareArticles() {
        fun registers(id: Long, kept: Boolean, shelf: String): State {
            val state = SyncEngine.initialState(1, id)
            return state.copy(kept = state.kept.copy(value = JsonPrimitive(kept)), shelf = state.shelf.copy(value = JsonPrimitive(shelf)))
        }
        val cached = listOf(
            CachedEntry(1, seq = 20),
            CachedEntry(2, seq = 10),
            CachedEntry(3, seq = 30),
            CachedEntry(4, seq = 5, deleted = true),
            CachedEntry(5, seq = 1),
        )
        val states = mapOf(
            1L to registers(1, true, SyncEngine.VALUE_LATER),
            2L to registers(2, true, SyncEngine.VALUE_DONE),
            3L to registers(3, false, SyncEngine.VALUE_LATER),
            4L to registers(4, true, SyncEngine.VALUE_LATER),
        )
        val shelves = savedArticles(cached, states).mapValues { (_, entries) -> entries.map { it.id } }
        assertEquals(listOf(2L, 1L), shelves.getValue(View.KEPT))
        assertEquals(listOf(1L, 3L), shelves.getValue(View.LATER))
        assertEquals(listOf(2L), shelves.getValue(View.DONE))
    }

    @Test fun restoredSettingsIncludeUnreadVisibility() {
        val initial = state().snapshot
        val settings = SyncObject("settings", 0, rev = 1, raw = """{"show_only_unread":true}""")
        val restored = restoredState(SyncEngine(Store(initial.copy(objects = initial.objects + settings))), 1)
        assertTrue(restored.readerSettings.showOnlyUnread)
    }
}
