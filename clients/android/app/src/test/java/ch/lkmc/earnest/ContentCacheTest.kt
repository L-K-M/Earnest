package ch.lkmc.earnest

import android.content.Context
import androidx.room.Room
import androidx.test.core.app.ApplicationProvider
import ch.lkmc.earnest.db.AppDatabase
import ch.lkmc.earnest.db.ContentEntity
import kotlinx.coroutines.runBlocking
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.SQLiteMode

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
@SQLiteMode(SQLiteMode.Mode.NATIVE)
class ContentCacheTest {
    private lateinit var db: AppDatabase

    @Before fun open() {
        db = Room.inMemoryDatabaseBuilder(ApplicationProvider.getApplicationContext<Context>(), AppDatabase::class.java)
            .allowMainThreadQueries()
            .build()
    }

    @After fun close() { db.close() }

    @Test fun cacheKeepsOnlyTheTwoHundredMostRecentlyUsedArticles() = runBlocking {
        for (id in 1L..201L) db.content().save(content(id))
        assertEquals(200, count())
        assertNull(db.content().get(1))
        assertNotNull(db.content().get(201))
    }

    @Test fun readingAnArticleProtectsItFromTheNextEviction() = runBlocking {
        for (id in 1L..200L) db.content().save(content(id))
        assertNotNull(db.content().get(1))
        db.content().save(content(201))
        assertNotNull(db.content().get(1))
        assertNull(db.content().get(2))
    }

    @Test fun upgradePrunesLegacyCacheToTheTwoHundredMostRecentlyUsedArticles() = runBlocking {
        val context = ApplicationProvider.getApplicationContext<Context>()
        val key = "d".repeat(64)
        val name = "earnest-$key.db"
        context.openOrCreateDatabase(name, Context.MODE_PRIVATE, null).use { old ->
            old.execSQL("CREATE TABLE sync_snapshot (id INTEGER PRIMARY KEY NOT NULL, json TEXT NOT NULL, version INTEGER NOT NULL)")
            old.execSQL("CREATE TABLE contents (entryId INTEGER PRIMARY KEY NOT NULL, html TEXT NOT NULL, text TEXT NOT NULL, sanitizer_version INTEGER NOT NULL, source TEXT NOT NULL, updated_at INTEGER NOT NULL)")
            old.execSQL("CREATE TABLE briefs (principalId INTEGER PRIMARY KEY NOT NULL, value TEXT NOT NULL, rev INTEGER NOT NULL)")
            for (id in 1L..195L) {
                old.execSQL(
                    "INSERT INTO contents VALUES (?, ?, ?, ?, ?, ?)",
                    arrayOf<Any>(id, "HTML $id", "Text $id", 1, "stored", id + 1),
                )
            }
            for (id in 196L..205L) {
                old.execSQL(
                    "INSERT INTO contents VALUES (?, ?, ?, ?, ?, ?)",
                    arrayOf<Any>(id, "HTML $id", "Text $id", 1, "stored", 1),
                )
            }
            old.version = 2
        }
        val upgraded = AppDatabase.get(context, key)
        try {
            val expectedIds = (1L..195L) + (201L..205L)
            val expected = expectedIds.map { id ->
                val updatedAt = if (id <= 195L) id + 1 else 1L
                listOf(id, "HTML $id", "Text $id", 1L, "stored", updatedAt, updatedAt)
            }
            val rows = upgraded.openHelper.readableDatabase.query(
                "SELECT entryId, html, text, sanitizer_version, source, updated_at, last_used_at FROM contents ORDER BY entryId",
            ).use { cursor ->
                buildList {
                    while (cursor.moveToNext()) {
                        add(
                            listOf(
                                cursor.getLong(0),
                                cursor.getString(1),
                                cursor.getString(2),
                                cursor.getLong(3),
                                cursor.getString(4),
                                cursor.getLong(5),
                                cursor.getLong(6),
                            ),
                        )
                    }
                }
            }
            assertEquals(200, rows.size)
            assertEquals(expected, rows)
        } finally {
            upgraded.close()
            context.deleteDatabase(name)
        }
    }

    @Test fun upgradeSeedsCacheRecencyFromTheLastContentUpdate() = runBlocking {
        val context = ApplicationProvider.getApplicationContext<Context>()
        val key = "c".repeat(64)
        val name = "earnest-$key.db"
        context.openOrCreateDatabase(name, Context.MODE_PRIVATE, null).use { old ->
            old.execSQL("CREATE TABLE sync_snapshot (id INTEGER PRIMARY KEY NOT NULL, json TEXT NOT NULL, version INTEGER NOT NULL)")
            old.execSQL("CREATE TABLE contents (entryId INTEGER PRIMARY KEY NOT NULL, html TEXT NOT NULL, text TEXT NOT NULL, sanitizer_version INTEGER NOT NULL, source TEXT NOT NULL, updated_at INTEGER NOT NULL)")
            old.execSQL("CREATE TABLE briefs (principalId INTEGER PRIMARY KEY NOT NULL, value TEXT NOT NULL, rev INTEGER NOT NULL)")
            old.execSQL("INSERT INTO contents VALUES (7, 'HTML', 'Text', 1, 'stored', 123)")
            old.version = 2
        }
        val upgraded = AppDatabase.get(context, key)
        try {
            val seededRecency = upgraded.openHelper.readableDatabase.query("SELECT last_used_at FROM contents WHERE entryId = 7").use { cursor ->
                cursor.moveToFirst()
                cursor.getLong(0)
            }
            assertEquals(123L, seededRecency)
            assertEquals("HTML", upgraded.content().get(7)?.html)
            val touchedRecency = upgraded.openHelper.readableDatabase.query("SELECT last_used_at FROM contents WHERE entryId = 7").use { cursor ->
                cursor.moveToFirst()
                cursor.getLong(0)
            }
            assertEquals(124L, touchedRecency)
        } finally {
            upgraded.close()
            context.deleteDatabase(name)
        }
    }

    private fun content(id: Long) = ContentEntity(id, "HTML $id", "Text $id", 1, "stored", id)

    private fun count(): Int = db.openHelper.readableDatabase.query("SELECT COUNT(*) FROM contents").use { cursor ->
        cursor.moveToFirst()
        cursor.getInt(0)
    }
}
