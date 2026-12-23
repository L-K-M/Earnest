package ch.lkmc.earnest

import android.content.Context
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.core.content.edit
import ch.lkmc.earnest.core.SyncEngine
import ch.lkmc.earnest.core.SyncObject

/** A device layout preference. A restored database may reuse IDs from an older generation. */
internal class NavigationPins(context: Context, accountKey: String?, generation: String) {
    private val preferences = context.getSharedPreferences("navigation", Context.MODE_PRIVATE)
    private val key = if (accountKey.isNullOrEmpty() || generation.isEmpty()) null else "$accountKey:$generation"

    // Preserve insertion order across launches. SharedPreferences string sets are unordered.
    var items: Set<FeedSelection> by mutableStateOf(
        key?.let { preferences.getString(it, null) }?.split(',')
            ?.mapNotNull(::decodeFeedSelection)?.filter { it.canPin }?.toSet().orEmpty(),
    )
        private set

    fun toggle(selection: FeedSelection) {
        if (key == null || !selection.canPin) return
        items = if (selection in items) items - selection else items + selection
        preferences.edit { putString(key, items.joinToString(",") { it.encoded() }) }
    }
}

private val FeedSelection.canPin: Boolean
    get() = when (this) {
        FeedSelection.All -> false
        is FeedSelection.Folder -> id > 0
        is FeedSelection.Subscription -> id > 0
    }

/** Resolve names and icons against the live snapshot, without discarding pins during a reload. */
internal fun pinnedSources(pins: Set<FeedSelection>, objects: List<SyncObject>): Map<FeedSelection, SyncObject> {
    if (pins.isEmpty()) return emptyMap()
    val live = mutableMapOf<FeedSelection, SyncObject>()
    for (source in objects) {
        if (source.deleted) continue
        val selection = when (source.kind) {
            SyncEngine.OBJECT_FOLDER -> FeedSelection.Folder(source.id)
            SyncEngine.OBJECT_SUBSCRIPTION -> FeedSelection.Subscription(source.id)
            else -> continue
        }
        if (selection in pins) live[selection] = source
    }
    return buildMap {
        for (pin in pins) live[pin]?.let { put(pin, it) }
    }
}
