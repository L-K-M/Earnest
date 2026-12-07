package ch.lkmc.earnest

import ch.lkmc.earnest.core.CachedEntry
import ch.lkmc.earnest.core.ReaderSettings
import ch.lkmc.earnest.core.River
import ch.lkmc.earnest.core.State
import ch.lkmc.earnest.core.SyncEngine
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonPrimitive

/**
 * Every article, newest first. The All articles screen uses the same slice
 * as the API's `view=all&direction=backward`; the reader actions are shared
 * with the other lists.
 */
internal fun allArticles(entries: List<CachedEntry>): List<CachedEntry> =
    entries.filterNot { it.deleted }.sortedByDescending { it.seq }

private val keptValue = JsonPrimitive(true)
private val laterValue = JsonPrimitive(SyncEngine.VALUE_LATER)
private val doneValue = JsonPrimitive(SyncEngine.VALUE_DONE)

/** Each shelf is oldest first. A kept article may also be on Later or Done. */
internal fun savedArticles(entries: List<CachedEntry>, states: Map<Long, State>): Map<View, List<CachedEntry>> {
    val kept = mutableListOf<CachedEntry>()
    val later = mutableListOf<CachedEntry>()
    val done = mutableListOf<CachedEntry>()
    for (entry in entries) {
        if (entry.deleted) continue
        val state = states[entry.id] ?: continue
        if (state.kept.value == keptValue) kept.add(entry)
        when (state.shelf.value) {
            laterValue -> later.add(entry)
            doneValue -> done.add(entry)
            else -> Unit
        }
    }
    return mapOf(
        View.KEPT to kept.apply { sortBy(CachedEntry::seq) },
        View.LATER to later.apply { sortBy(CachedEntry::seq) },
        View.DONE to done.apply { sortBy(CachedEntry::seq) },
    )
}

private val readerSettingsJson = Json { ignoreUnknownKeys = true }

internal fun restoredState(engine: SyncEngine, principal: Long): UiState {
    val snapshot = engine.snapshot()
    val states = engine.states(principal)
    val cadences = snapshot.objects.filter { it.kind == SyncEngine.OBJECT_SUBSCRIPTION && !it.deleted }
        .associate { it.id to River.cadence(it) }
    val settings = snapshot.objects.firstOrNull { it.kind == River.SETTINGS && !it.deleted }
    val readerSettings = settings?.let {
        runCatching { readerSettingsJson.decodeFromString(ReaderSettings.serializer(), it.raw) }.getOrNull()
    }
    return UiState(
        snapshot = snapshot,
        principalId = principal,
        states = states,
        cadences = cadences,
        readerSettings = readerSettings ?: ReaderSettings(),
        readerSettingsRev = settings?.rev ?: 0L,
        readerSettingsUi = ReaderSettingsUi(loaded = readerSettings, loadedRev = settings?.rev ?: 0L),
    )
}
