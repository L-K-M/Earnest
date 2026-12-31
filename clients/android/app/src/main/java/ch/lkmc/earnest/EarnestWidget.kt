package ch.lkmc.earnest

import android.content.Context
import android.content.Intent
import androidx.compose.material3.ColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.core.net.toUri
import androidx.glance.GlanceId
import androidx.glance.GlanceModifier
import androidx.glance.Image
import androidx.glance.ImageProvider
// Glance composes without Compose UI, so only its own LocalContext exists here.
import androidx.glance.LocalContext
import androidx.glance.action.clickable
import androidx.glance.appwidget.GlanceAppWidget
import androidx.glance.appwidget.GlanceAppWidgetReceiver
import androidx.glance.appwidget.action.actionStartActivity
import androidx.glance.appwidget.appWidgetBackground
import androidx.glance.appwidget.cornerRadius
import androidx.glance.appwidget.lazy.LazyColumn
import androidx.glance.appwidget.lazy.items
import androidx.glance.appwidget.provideContent
import androidx.glance.appwidget.updateAll
import androidx.glance.background
import androidx.glance.color.ColorProvider
import androidx.glance.layout.Alignment
import androidx.glance.layout.Column
import androidx.glance.layout.Row
import androidx.glance.layout.Spacer
import androidx.glance.layout.fillMaxSize
import androidx.glance.layout.fillMaxWidth
import androidx.glance.layout.padding
import androidx.glance.layout.size
import androidx.glance.layout.width
import androidx.glance.text.FontFamily
import androidx.glance.text.FontWeight
import androidx.glance.text.Text
import androidx.glance.text.TextStyle
import ch.lkmc.earnest.core.CachedEntry
import ch.lkmc.earnest.core.SyncEngine
import ch.lkmc.earnest.core.SyncSnapshot
import ch.lkmc.earnest.core.SyncStore
import ch.lkmc.earnest.db.AppDatabase
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.JsonPrimitive

/**
 * The home-screen widget: the newest unread headlines and nothing else. It
 * shows no unread count, by design.
 */
class EarnestWidget : GlanceAppWidget() {
    override suspend fun provideGlance(context: Context, id: GlanceId) {
        val headlines = withContext(Dispatchers.IO) { WidgetData.headlines(context) }
        provideContent {
            WidgetContent(headlines)
        }
    }
}

/** The widget's content, separate so a test can render any state directly. */
@Composable
internal fun WidgetContent(result: WidgetData.Headlines) {
    val context = LocalContext.current
    val paper = dayNight { it.surface }
    val ink = dayNight { it.onSurface }
    val quiet = dayNight { it.onSurfaceVariant }
    Column(
        modifier = GlanceModifier
            .fillMaxSize()
            .appWidgetBackground()
            .background(paper)
            .cornerRadius(WidgetCorner)
            .clickable(actionStartActivity(Intent(context, MainActivity::class.java)))
            .padding(horizontal = ReaderSpace.md, vertical = ReaderSpace.sm),
    ) {
        Row(GlanceModifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
            Image(ImageProvider(R.drawable.brand_icon), contentDescription = null, modifier = GlanceModifier.size(WidgetMark))
            Spacer(GlanceModifier.width(ReaderSpace.xs))
            Text(
                "Latest",
                style = TextStyle(color = ink, fontSize = WidgetTitle, fontWeight = FontWeight.Bold, fontFamily = FontFamily.Serif),
                maxLines = 1,
            )
        }
        if (!result.signedIn) {
            Text(
                "Sign in to Earnest to see headlines.",
                style = TextStyle(color = quiet, fontSize = WidgetHeadline),
                modifier = GlanceModifier.padding(top = ReaderSpace.sm),
            )
        } else if (result.entries.isEmpty()) {
            Text(
                "No unread headlines. Open Earnest to sync.",
                style = TextStyle(color = quiet, fontSize = WidgetHeadline),
                modifier = GlanceModifier.padding(top = ReaderSpace.sm),
            )
        }
        // A list scrolls, so a short widget never cuts a headline in half for good.
        LazyColumn(GlanceModifier.fillMaxWidth().defaultWeight()) {
            items(result.entries, itemId = { it.id }) { entry ->
                Text(
                    entry.title,
                    style = TextStyle(color = ink, fontSize = WidgetHeadline, fontFamily = FontFamily.Serif),
                    maxLines = HEADLINE_LINES,
                    modifier = GlanceModifier
                        .fillMaxWidth()
                        .padding(top = ReaderSpace.sm)
                        .clickable(
                            actionStartActivity(
                                Intent(context, MainActivity::class.java).apply {
                                    data = "earnest://entry/${entry.id}".toUri()
                                },
                            ),
                        ),
                )
            }
        }
    }
}

// A widget lives on the home screen, so it follows the device rather than the app's theme.
private fun dayNight(role: (ColorScheme) -> Color) = ColorProvider(day = role(LightColors), night = role(DarkColors))

private val WidgetCorner = 24.dp
private val WidgetMark = 24.dp
private val WidgetTitle = 16.sp
private val WidgetHeadline = 14.sp
private const val HEADLINE_LINES = 2

class EarnestWidgetReceiver : GlanceAppWidgetReceiver() {
    override val glanceAppWidget: GlanceAppWidget = EarnestWidget()
}

internal object WidgetData {
    /** What the widget shows: whether an account is signed in, and its headlines. */
    internal data class Headlines(val signedIn: Boolean, val entries: List<CachedEntry>)

    /** Reads the cached snapshot once; the widget has no network access. */
    fun headlines(context: Context): Headlines {
        val session = Secrets(context).current() ?: return Headlines(signedIn = false, entries = emptyList())
        val result = headlines(session, AppDatabase.get(context, session.identity.cacheKey))
        // The account may have changed while the snapshot was read.
        if (Secrets(context).current() != session) return Headlines(signedIn = false, entries = emptyList())
        return result
    }

    /** The signed-in account's headlines; kept separate so tests need no Keystore. */
    internal fun headlines(session: AuthenticatedSession, db: AppDatabase): Headlines =
        Headlines(signedIn = true, entries = cachedHeadlines(db, session.identity.principalId))

    /**
     * The newest unread headlines in an account's cache, or none when it cannot
     * be read. Reads through the store, which owns the row layout.
     */
    internal fun cachedHeadlines(db: AppDatabase, principalId: Long): List<CachedEntry> {
        val snapshot = runCatching { RoomSyncStore(db).load() }.getOrNull() ?: return emptyList()
        return headlines(snapshot, principalId)
    }

    /**
     * The newest live headlines that are still unread and not Done, newest
     * first; deleted entries never appear. Effective states include the
     * pending outbox, so an action not yet synced still hides its article.
     */
    internal fun headlines(snapshot: SyncSnapshot, principalId: Long): List<CachedEntry> {
        val states = SyncEngine(SnapshotStore(snapshot)).states(principalId)
        return snapshot.entries
            .filterNot { it.deleted }
            .filter { entry ->
                val state = states[entry.id]
                state == null || (state.seen.value == JsonPrimitive(SyncEngine.VALUE_UNSEEN) &&
                    state.shelf.value != JsonPrimitive(SyncEngine.VALUE_DONE))
            }
            .sortedBy { it.seq }
            .takeLast(HEADLINES)
            .reversed()
    }

    private const val HEADLINES = 5
}

/** A store over one in-memory snapshot, so the engine can project effective states. */
private class SnapshotStore(private val snapshot: SyncSnapshot) : SyncStore {
    override fun load(): SyncSnapshot = snapshot
    override fun save(snapshot: SyncSnapshot) {}
}

/**
 * Redraws every placed widget after a sync. Best effort: a widget failure must
 * not fail the sync, but cancellation still propagates so the caller's
 * coroutine or worker stops instead of reporting success.
 */
internal suspend fun refreshWidgets(context: Context) {
    try {
        EarnestWidget().updateAll(context)
    } catch (cancelled: CancellationException) {
        throw cancelled
    } catch (_: Exception) {
        // The next sync redraws the widget.
    }
}
