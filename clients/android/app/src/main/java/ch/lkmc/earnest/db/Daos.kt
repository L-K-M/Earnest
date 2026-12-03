package ch.lkmc.earnest.db

import androidx.room.Dao
import androidx.room.Insert
import androidx.room.OnConflictStrategy
import androidx.room.Query
import androidx.room.Transaction

private const val SNAPSHOT_READ_CHUNK_BYTES = 256 * 1024

@Dao
abstract class SyncSnapshotDao {
    /**
     * Keep each cursor result below Android's CursorWindow limit, including for
     * oversized rows written by older versions. One transaction pins the row
     * across all reads so a concurrent flush cannot mix snapshot revisions.
     */
    @Transaction
    open fun load(): SyncSnapshotEntity? {
        val version = version() ?: return null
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
        return SyncSnapshotEntity(json = encoded.decodeToString(throwOnInvalidSequence = true), version = version)
    }

    @Query("SELECT length(CAST(json AS BLOB)) FROM sync_snapshot WHERE id = 1")
    protected abstract fun byteCount(): Int?

    @Query("SELECT substr(CAST(json AS BLOB), :start, :length) FROM sync_snapshot WHERE id = 1")
    protected abstract fun readChunk(start: Int, length: Int): ByteArray?

    /** The snapshot's monotonic write counter; callers compare it before decoding the row. */
    @Query("SELECT version FROM sync_snapshot WHERE id = 1")
    abstract fun version(): Long?

    /** Atomically rewrites the snapshot and bumps the write counter; returns rows affected. */
    @Query("UPDATE sync_snapshot SET json = :json, version = version + 1 WHERE id = 1")
    abstract fun rewrite(json: String): Int

    @Insert(onConflict = OnConflictStrategy.REPLACE)
    abstract fun save(entity: SyncSnapshotEntity)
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
