package ch.lkmc.earnest.db

import androidx.room.ColumnInfo
import androidx.room.Entity
import androidx.room.PrimaryKey

/**
 * The sync snapshot's meta row: cursor, positions and outbox as JSON. Entries,
 * states and objects have one row each in the tables below. Rows written
 * before database version 4 hold the whole snapshot instead ([FORMAT_WHOLE]);
 * the store splits them into rows on first load.
 */
@Entity(tableName = "sync_snapshot")
data class SyncSnapshotEntity(
    @PrimaryKey val id: Int = 1,
    val json: String,
    /** Monotonic write counter, bumped by the writer on every flush; a change token for readers. */
    val version: Long = 0,
    /** [FORMAT_ROWS] for every row this version writes; the column default marks older rows. */
    @ColumnInfo(defaultValue = "1") val format: Int,
) {
    companion object {
        const val FORMAT_WHOLE = 1
        const val FORMAT_ROWS = 2
    }
}

/** The meta row's write counter and layout, read without its JSON. */
data class SyncSnapshotHeader(val version: Long, val format: Int)

/** One cached entry of the sync snapshot, as JSON. */
@Entity(tableName = "sync_entries")
data class SyncEntryRow(
    @PrimaryKey val id: Long,
    val json: String,
)

/** One principal's state for one entry, as JSON. */
@Entity(tableName = "sync_states", primaryKeys = ["principal", "entry_id"])
data class SyncStateRow(
    val principal: Long,
    @ColumnInfo(name = "entry_id") val entryId: Long,
    val json: String,
)

/** One revisioned object (subscription, folder, label, mute, settings...), as JSON. */
@Entity(tableName = "sync_objects", primaryKeys = ["kind", "id"])
data class SyncObjectRow(
    val kind: String,
    val id: Long,
    val json: String,
)

/** A snapshot row read in rowid order, for keyset paging; [json] is null when the row is too large to read at once. */
data class StoredSyncRow(val position: Long, val json: String?)

/** Cached reader content, written when a view opens an entry. */
@Entity(tableName = "contents")
data class ContentEntity(
    @PrimaryKey val entryId: Long,
    val html: String,
    val text: String,
    @ColumnInfo(name = "sanitizer_version") val sanitizerVersion: Long,
    val source: String,
    @ColumnInfo(name = "updated_at") val updatedAt: Long,
    @ColumnInfo(name = "last_used_at") val lastUsedAt: Long = 0,
)

/** Cached Today briefs, so the top of the river survives offline. */
@Entity(tableName = "briefs")
data class BriefEntity(
    @PrimaryKey val principalId: Long,
    val value: String,
    val rev: Long,
)
