package ch.lkmc.earnest.db

import androidx.room.Dao
import androidx.room.Insert
import androidx.room.OnConflictStrategy
import androidx.room.Query
import androidx.room.Transaction

private const val SNAPSHOT_READ_CHUNK_BYTES = 256 * 1024
internal const val DELETE_BATCH_ROWS = 500

@Dao
abstract class SyncSnapshotDao {
    /**
     * Reads the meta row in chunks below Android's CursorWindow limit, which
     * also covers a long offline outbox and the whole-snapshot rows written
     * before database version 4. One transaction pins the row across all
     * reads so a concurrent flush cannot mix snapshot revisions.
     */
    @Transaction
    open fun load(): SyncSnapshotEntity? {
        val header = header() ?: return null
        val encoded = ByteArray(checkNotNull(byteCount()))
        var offset = 0
        while (offset < encoded.size) {
            val length = minOf(SNAPSHOT_READ_CHUNK_BYTES, encoded.size - offset)
            val chunk = checkNotNull(readChunk(offset + 1, length))
            check(chunk.size == length) { "Incomplete sync snapshot read" }
            chunk.copyInto(encoded, offset)
            offset += length
        }
        // Decode only after reassembly: a byte boundary can split UTF-8 text.
        return SyncSnapshotEntity(
            json = encoded.decodeToString(throwOnInvalidSequence = true),
            version = header.version,
            format = header.format,
        )
    }

    @Query("SELECT length(CAST(json AS BLOB)) FROM sync_snapshot WHERE id = 1")
    protected abstract fun byteCount(): Int?

    @Query("SELECT substr(CAST(json AS BLOB), :start, :length) FROM sync_snapshot WHERE id = 1")
    protected abstract fun readChunk(start: Int, length: Int): ByteArray?

    /** The snapshot's monotonic write counter; callers compare it before decoding the rows. */
    @Query("SELECT version FROM sync_snapshot WHERE id = 1")
    abstract fun version(): Long?

    @Query("SELECT version, format FROM sync_snapshot WHERE id = 1")
    abstract fun header(): SyncSnapshotHeader?

    @Query("UPDATE sync_snapshot SET version = :version WHERE id = 1")
    abstract fun setVersion(version: Long)

    @Insert(onConflict = OnConflictStrategy.REPLACE)
    abstract fun save(entity: SyncSnapshotEntity)

    // Rows are paged by rowid, which SQLite can seek to directly. A row larger
    // than inlineBytes comes back without its JSON, since one row must fit a
    // CursorWindow; the caller reads it in chunks.
    @Query("SELECT rowid AS position, CASE WHEN length(CAST(json AS BLOB)) <= :inlineBytes THEN json END AS json FROM sync_entries WHERE rowid > :after ORDER BY rowid LIMIT :limit")
    abstract fun entries(after: Long, limit: Int, inlineBytes: Int): List<StoredSyncRow>

    @Query("SELECT rowid AS position, CASE WHEN length(CAST(json AS BLOB)) <= :inlineBytes THEN json END AS json FROM sync_states WHERE rowid > :after ORDER BY rowid LIMIT :limit")
    abstract fun states(after: Long, limit: Int, inlineBytes: Int): List<StoredSyncRow>

    @Query("SELECT rowid AS position, CASE WHEN length(CAST(json AS BLOB)) <= :inlineBytes THEN json END AS json FROM sync_objects WHERE rowid > :after ORDER BY rowid LIMIT :limit")
    abstract fun objects(after: Long, limit: Int, inlineBytes: Int): List<StoredSyncRow>

    @Insert(onConflict = OnConflictStrategy.REPLACE)
    abstract fun putEntries(rows: List<SyncEntryRow>)

    @Insert(onConflict = OnConflictStrategy.REPLACE)
    abstract fun putStates(rows: List<SyncStateRow>)

    @Insert(onConflict = OnConflictStrategy.REPLACE)
    abstract fun putObjects(rows: List<SyncObjectRow>)

    // Callers pass at most DELETE_BATCH_ROWS ids, below SQLite's 999 bound
    // variables on API 29.
    @Query("DELETE FROM sync_entries WHERE id IN (:ids)")
    abstract fun deleteEntries(ids: List<Long>)

    @Query("DELETE FROM sync_states WHERE principal = :principal AND entry_id IN (:entryIds)")
    abstract fun deleteStates(principal: Long, entryIds: List<Long>)

    @Query("DELETE FROM sync_objects WHERE kind = :kind AND id IN (:ids)")
    abstract fun deleteObjects(kind: String, ids: List<Long>)

    @Query("DELETE FROM sync_entries")
    abstract fun clearEntries()

    @Query("DELETE FROM sync_states")
    abstract fun clearStates()

    @Query("DELETE FROM sync_objects")
    abstract fun clearObjects()
}

@Dao
abstract class ContentDao {
    @Transaction
    open suspend fun get(entryId: Long): ContentEntity? {
        val row = getRow(entryId) ?: return null
        touch(entryId)
        return row
    }

    @Transaction
    open suspend fun save(entity: ContentEntity) {
        insert(entity.copy(lastUsedAt = nextRecency()))
        prune(CACHE_LIMIT)
    }

    @Query("DELETE FROM contents WHERE entryId = :entryId")
    abstract suspend fun delete(entryId: Long)

    @Query("SELECT * FROM contents WHERE entryId = :entryId")
    protected abstract suspend fun getRow(entryId: Long): ContentEntity?

    @Insert(onConflict = OnConflictStrategy.REPLACE)
    protected abstract suspend fun insert(entity: ContentEntity)

    @Query("UPDATE contents SET last_used_at = (SELECT COALESCE(MAX(last_used_at), 0) + 1 FROM contents) WHERE entryId = :entryId")
    protected abstract suspend fun touch(entryId: Long)

    @Query("SELECT COALESCE(MAX(last_used_at), 0) + 1 FROM contents")
    protected abstract suspend fun nextRecency(): Long

    @Query("DELETE FROM contents WHERE entryId NOT IN (SELECT entryId FROM contents ORDER BY last_used_at DESC, updated_at DESC, entryId DESC LIMIT :limit)")
    protected abstract suspend fun prune(limit: Int)

    companion object {
        const val CACHE_LIMIT = 200
    }
}

@Dao
interface BriefDao {
    @Query("SELECT * FROM briefs ORDER BY rev DESC")
    suspend fun get(): List<BriefEntity>

    @Insert(onConflict = OnConflictStrategy.REPLACE)
    suspend fun saveAll(briefs: List<BriefEntity>)

    @Query("DELETE FROM briefs")
    suspend fun clear()
}
