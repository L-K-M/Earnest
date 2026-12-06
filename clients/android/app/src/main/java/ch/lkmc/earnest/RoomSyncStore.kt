package ch.lkmc.earnest

import ch.lkmc.earnest.core.CachedEntry
import ch.lkmc.earnest.core.CachedPosition
import ch.lkmc.earnest.core.Pending
import ch.lkmc.earnest.core.Revision
import ch.lkmc.earnest.core.State
import ch.lkmc.earnest.core.SyncObject
import ch.lkmc.earnest.core.SyncSnapshot
import ch.lkmc.earnest.core.SyncStore
import ch.lkmc.earnest.db.AppDatabase
import ch.lkmc.earnest.db.StoredSyncRow
import ch.lkmc.earnest.db.SyncEntryRow
import ch.lkmc.earnest.db.SyncObjectRow
import ch.lkmc.earnest.db.SyncSnapshotEntity
import ch.lkmc.earnest.db.SyncStateRow
import kotlinx.serialization.KSerializer
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json

/**
 * Persists the snapshot as one row per entry, state and object, plus a meta
 * row with the cursor, positions and outbox. [save] only records the latest
 * snapshot; [flush] writes the rows that differ from what this store last
 * loaded or flushed, in one Room transaction, so a change page is durable and
 * atomic and marking one article read no longer rewrites the whole account.
 *
 * The meta row's version fences that diff. Every flush bumps it in the same
 * transaction as its rows, so a matching version means the rows still hold
 * this store's baseline. When it does not match, for example because another
 * store instance wrote, the flush rewrites every row: the last writer wins,
 * as it did when the snapshot was one document.
 *
 * Entries load in id order and states and objects in write order; only the
 * outbox and positions keep the order they were saved in.
 */
class RoomSyncStore(private val db: AppDatabase) : SyncStore {
    private val json = Json { ignoreUnknownKeys = true }
    private val lock = Any()
    private var pending: SyncSnapshot? = null
    // What the rows held after this store's last load or flush; null forces a full rewrite.
    private var stored: Stored? = null

    override fun load(): SyncSnapshot = synchronized(lock) {
        val loaded = db.runInTransaction<Stored> { read() }
        stored = loaded
        loaded.snapshot
    }

    /** The meta row's write counter; every flush that writes increments it. */
    override fun version(): Long = db.snapshot().version() ?: 0

    override fun save(snapshot: SyncSnapshot) {
        synchronized(lock) { pending = snapshot }
    }

    override fun flush() {
        synchronized(lock) {
            val next = pending ?: return
            val base = stored
            // Diff before the transaction: it only reads memory.
            val changes = base?.let { changes(it.snapshot, next) }
            stored = db.runInTransaction<Stored> {
                val header = db.snapshot().header()
                when {
                    base == null || changes == null || header == null || header.version != base.version ||
                        header.format != SyncSnapshotEntity.FORMAT_ROWS -> {
                        val version = (header?.version ?: 0) + 1
                        writeAll(next, version)
                        Stored(next, version)
                    }
                    changes.isEmpty -> Stored(next, base.version)
                    else -> {
                        writeChanges(next, changes, base.version + 1)
                        Stored(next, base.version + 1)
                    }
                }
            }
            pending = null
        }
    }

    private fun read(): Stored {
        val dao = db.snapshot()
        val row = dao.load() ?: return Stored(SyncSnapshot(Revision("", 0)), 0)
        if (row.format != SyncSnapshotEntity.FORMAT_ROWS) {
            // Written before database version 4: the whole snapshot in one row.
            // Converting keeps the version, since the content is unchanged.
            val snapshot = json.decodeFromString(SyncSnapshot.serializer(), row.json)
            writeAll(snapshot, row.version)
            return Stored(snapshot, row.version)
        }
        val meta = json.decodeFromString(StoredMeta.serializer(), row.json)
        val snapshot = SyncSnapshot(
            cursor = meta.cursor,
            entries = readRows(dao::entries, CachedEntry.serializer()),
            states = readRows(dao::states, State.serializer()),
            objects = readRows(dao::objects, SyncObject.serializer()),
            positions = meta.positions,
            outbox = meta.outbox,
        )
        return Stored(snapshot, row.version)
    }

    private fun <T> readRows(page: (after: Long, limit: Int) -> List<StoredSyncRow>, serializer: KSerializer<T>): List<T> {
        val items = ArrayList<T>()
        var after = Long.MIN_VALUE
        while (true) {
            val rows = page(after, READ_PAGE_ROWS)
            rows.mapTo(items) { json.decodeFromString(serializer, it.json) }
            if (rows.size < READ_PAGE_ROWS) return items
            after = rows.last().position
        }
    }

    private fun writeAll(snapshot: SyncSnapshot, version: Long) {
        val dao = db.snapshot()
        dao.clearEntries()
        dao.clearStates()
        dao.clearObjects()
        // Encode in slices so a large account never holds every encoded row at once.
        snapshot.entries.chunked(WRITE_SLICE_ROWS) { dao.putEntries(it.map(::entryRow)) }
        snapshot.states.chunked(WRITE_SLICE_ROWS) { dao.putStates(it.map(::stateRow)) }
        snapshot.objects.chunked(WRITE_SLICE_ROWS) { dao.putObjects(it.map(::objectRow)) }
        writeMeta(snapshot, version)
    }

    private fun writeChanges(snapshot: SyncSnapshot, changes: Changes, version: Long) {
        val dao = db.snapshot()
        changes.entries.removed.forEach(dao::deleteEntry)
        changes.states.removed.forEach { (principal, entryId) -> dao.deleteState(principal, entryId) }
        changes.objects.removed.forEach { (kind, id) -> dao.deleteObject(kind, id) }
        changes.entries.put.chunked(WRITE_SLICE_ROWS) { dao.putEntries(it.map(::entryRow)) }
        changes.states.put.chunked(WRITE_SLICE_ROWS) { dao.putStates(it.map(::stateRow)) }
        changes.objects.put.chunked(WRITE_SLICE_ROWS) { dao.putObjects(it.map(::objectRow)) }
        if (changes.meta) writeMeta(snapshot, version) else dao.setVersion(version)
    }

    private fun writeMeta(snapshot: SyncSnapshot, version: Long) {
        val meta = StoredMeta(snapshot.cursor, snapshot.positions, snapshot.outbox)
        db.snapshot().save(
            SyncSnapshotEntity(
                json = json.encodeToString(StoredMeta.serializer(), meta),
                version = version,
                format = SyncSnapshotEntity.FORMAT_ROWS,
            )
        )
    }

    private fun entryRow(entry: CachedEntry) = SyncEntryRow(entry.id, json.encodeToString(CachedEntry.serializer(), entry))

    private fun stateRow(state: State) = SyncStateRow(state.principal, state.entryId, json.encodeToString(State.serializer(), state))

    private fun objectRow(obj: SyncObject) = SyncObjectRow(obj.kind, obj.id, json.encodeToString(SyncObject.serializer(), obj))

    private class Stored(val snapshot: SyncSnapshot, val version: Long)

    /** The meta row's JSON: the snapshot parts that are small and saved whole. */
    @Serializable
    private data class StoredMeta(
        val cursor: Revision,
        val positions: List<CachedPosition> = emptyList(),
        val outbox: List<Pending> = emptyList(),
    )

    private class Changes(
        val entries: RowChanges<Long, CachedEntry>,
        val states: RowChanges<Pair<Long, Long>, State>,
        val objects: RowChanges<Pair<String, Long>, SyncObject>,
        val meta: Boolean,
    ) {
        val isEmpty get() = !meta && entries.isEmpty && states.isEmpty && objects.isEmpty
    }

    private fun changes(old: SyncSnapshot, new: SyncSnapshot) = Changes(
        entries = rowChanges(old.entries, new.entries) { it.id },
        states = rowChanges(old.states, new.states) { it.principal to it.entryId },
        objects = rowChanges(old.objects, new.objects) { it.kind to it.id },
        meta = old.cursor != new.cursor || old.positions != new.positions || old.outbox != new.outbox,
    )

    private companion object {
        const val READ_PAGE_ROWS = 1000
        const val WRITE_SLICE_ROWS = 1000
    }
}

/** The rows to write and the keys to delete to turn one collection into another. */
internal class RowChanges<K, T>(val put: List<T>, val removed: List<K>) {
    val isEmpty get() = put.isEmpty() && removed.isEmpty()
}

/**
 * Compares two versions of a keyed collection. The engine replaces only the
 * items it changes, so an unchanged item is usually the same instance and the
 * identity check skips the deep comparison.
 */
internal fun <K, T> rowChanges(old: List<T>, new: List<T>, key: (T) -> K): RowChanges<K, T> {
    if (old === new) return RowChanges(emptyList(), emptyList())
    val previous = HashMap<K, T>(old.size * 2)
    for (item in old) previous[key(item)] = item
    val put = ArrayList<T>()
    for (item in new) {
        val before = previous.remove(key(item))
        if (before == null || (before !== item && before != item)) put += item
    }
    // Whatever was not matched no longer exists.
    return RowChanges(put, previous.keys.toList())
}
