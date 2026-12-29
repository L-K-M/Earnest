package ch.lkmc.earnest

import android.app.Application
import android.content.Context
import android.view.View
import android.view.ViewGroup
import android.widget.FrameLayout
import android.widget.TextView
import androidx.compose.ui.unit.DpSize
import androidx.compose.ui.unit.dp
import androidx.glance.GlanceId
import androidx.glance.appwidget.GlanceAppWidget
import androidx.glance.appwidget.compose
import androidx.glance.appwidget.provideContent
import androidx.test.core.app.ApplicationProvider
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.SQLiteMode

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
@SQLiteMode(SQLiteMode.Mode.NATIVE)
class WidgetRenderTest {
    private val context get() = ApplicationProvider.getApplicationContext<Application>()

    /** Renders a fixed state; the real widget reads it from WidgetData. */
    private class FixedWidget(private val result: WidgetData.Headlines) : GlanceAppWidget() {
        override suspend fun provideGlance(context: Context, id: GlanceId) {
            provideContent { WidgetContent(result) }
        }
    }

    private suspend fun render(result: WidgetData.Headlines): List<String> {
        val views = withTimeout(RENDER_TIMEOUT_MS) {
            FixedWidget(result).compose(context, size = DpSize(250.dp, 180.dp))
        }
        return texts(views.apply(context, FrameLayout(context)))
    }

    @Test fun theWidgetComposesIntoViewsALauncherCanShow() = runBlocking<Unit> {
        Secrets(context).clearToken()
        val views = withTimeout(RENDER_TIMEOUT_MS) {
            EarnestWidget().compose(context, size = DpSize(250.dp, 180.dp))
        }
        val shown = texts(views.apply(context, FrameLayout(context)))
        assertTrue("the widget showed $shown", "Latest" in shown)
        assertTrue("a signed-out widget must say how to sign in", "Sign in to Earnest to see headlines." in shown)
    }

    @Test fun aSignedInWidgetWithNoUnreadSaysSo() = runBlocking<Unit> {
        val shown = render(WidgetData.Headlines(signedIn = true, entries = emptyList()))
        assertTrue("the widget showed $shown", "Latest" in shown)
        assertTrue("the widget showed $shown", "No unread headlines. Open Earnest to sync." in shown)
        assertFalse("the widget showed $shown", "Sign in to Earnest to see headlines." in shown)
    }

    private fun texts(view: View): List<String> = when (view) {
        is TextView -> listOf(view.text.toString())
        is ViewGroup -> (0 until view.childCount).flatMap { texts(view.getChildAt(it)) }
        else -> emptyList()
    }
}

private const val RENDER_TIMEOUT_MS = 15_000L
