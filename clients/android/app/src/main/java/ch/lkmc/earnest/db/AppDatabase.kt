package ch.lkmc.earnest.db

import android.content.Context
import androidx.room.Database
import androidx.room.Room
import androidx.room.RoomDatabase
import androidx.room.migration.Migration
import androidx.sqlite.db.SupportSQLiteDatabase

@Database(
    entities = [SyncSnapshotEntity::class, ContentEntity::class, BriefEntity::class],
    version = 3,
    exportSchema = false,
)
abstract class AppDatabase : RoomDatabase() {
    abstract fun snapshot(): SyncSnapshotDao
    abstract fun content(): ContentDao
    abstract fun briefs(): BriefDao

    companion object {
        private val instances = mutableMapOf<String, AppDatabase>()

        /** Adds the snapshot write counter used as a cheap change token. */
        private val MIGRATION_1_2 = object : Migration(1, 2) {
            override fun migrate(db: SupportSQLiteDatabase) {
                db.execSQL("ALTER TABLE sync_snapshot ADD COLUMN version INTEGER NOT NULL DEFAULT 0")
            }
        }

        /** Seeds offline-cache recency from the last content update. */
        private val MIGRATION_2_3 = object : Migration(2, 3) {
            override fun migrate(db: SupportSQLiteDatabase) {
                db.execSQL("ALTER TABLE contents ADD COLUMN last_used_at INTEGER NOT NULL DEFAULT 0")
                db.execSQL("UPDATE contents SET last_used_at = updated_at")
                db.execSQL("DELETE FROM contents WHERE entryId NOT IN (SELECT entryId FROM contents ORDER BY last_used_at DESC, updated_at DESC, entryId DESC LIMIT ${ContentDao.CACHE_LIMIT})")
            }
        }

        fun get(context: Context, accountKey: String): AppDatabase = synchronized(this) {
            require(accountKey.matches(Regex("[0-9a-f]{64}"))) { "invalid account cache key" }
            val name = "earnest-$accountKey.db"
            val path = context.getDatabasePath(name).absolutePath
            instances.getOrPut(path) {
                Room.databaseBuilder(context.applicationContext, AppDatabase::class.java, name)
                    .addMigrations(MIGRATION_1_2, MIGRATION_2_3)
                    .build()
            }
        }
    }
}
