package ch.lkmc.earnest

import androidx.activity.OnBackPressedDispatcher
import androidx.activity.compose.LocalOnBackPressedDispatcherOwner
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsNotDisplayed
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.lifecycle.viewmodel.compose.viewModel
import ch.lkmc.earnest.core.CachedEntry
import ch.lkmc.earnest.core.ReaderSettings
import ch.lkmc.earnest.core.Revision
import ch.lkmc.earnest.core.SyncEngine
import ch.lkmc.earnest.core.SyncObject
import ch.lkmc.earnest.core.SyncSnapshot
import kotlinx.serialization.json.JsonPrimitive
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w400dp-h800dp")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class DrawerBackTest {
    @get:Rule val compose = createComposeRule()

    private var back: OnBackPressedDispatcher? = null

    private fun show(state: UiState = UiState(
        snapshot = SyncSnapshot(
            Revision("generation", 1),
            entries = listOf(CachedEntry(7, title = "An article to expand")),
        ),
    )) {
        compose.setContent {
            back = LocalOnBackPressedDispatcherOwner.current?.onBackPressedDispatcher
            EarnestTheme(ThemeSetting.LIGHT) {
                MainScaffold(
                    model = viewModel(),
                    state = state,
                    theme = ThemeSetting.LIGHT, onThemeChange = {}, initialEntry = null, notificationId = null,
                    intentDelivery = 0, notificationsDenied = false, onRequestNotifications = {},
                )
            }
        }
    }

    private fun openDrawer() {
        compose.onNodeWithContentDescription("Folders and feeds").performClick()
        compose.waitForIdle()
        compose.onNodeWithTag("reader-drawer").assertIsDisplayed()
    }

    private fun pressBack() {
        compose.runOnIdle {
            val dispatcher = checkNotNull(back)
            // With no callback to take it, Back would leave the app.
            assertTrue("an open drawer must take Back", dispatcher.hasEnabledCallbacks())
            dispatcher.onBackPressed()
        }
        compose.waitForIdle()
    }

    @Test fun backClosesTheDrawerInsteadOfLeavingTheApp() {
        show()
        openDrawer()
        pressBack()
        compose.onNodeWithTag("reader-drawer").assertIsNotDisplayed()
    }

    @Test fun backClosesTheDrawerBeforeItCollapsesTheArticleBeneath() {
        show()
        compose.onNodeWithText("Articles").performClick()
        compose.onNodeWithText("An article to expand").performClick()
        openDrawer()
        pressBack()
        compose.onNodeWithTag("reader-drawer").assertIsNotDisplayed()
        compose.onNodeWithText("Collapse").assertExists()
    }

    @Test fun switchingFoldersKeepsEachFoldersUnreadList() {
        val read = SyncEngine.initialState(1, 2).let { state ->
            state.copy(seen = state.seen.copy(value = JsonPrimitive(SyncEngine.VALUE_SEEN)))
        }
        show(UiState(
            snapshot = SyncSnapshot(
                Revision("generation", 1),
                entries = listOf(
                    CachedEntry(1, subscriptionId = 11, seq = 1, title = "New science article"),
                    CachedEntry(2, subscriptionId = 11, seq = 2, title = "Read science article"),
                    CachedEntry(3, subscriptionId = 12, seq = 3, title = "New books article"),
                ),
                objects = listOf(
                    SyncObject(SyncEngine.OBJECT_FOLDER, 1, name = "Science", rev = 1),
                    SyncObject(SyncEngine.OBJECT_FOLDER, 2, name = "Books", rev = 1),
                    SyncObject(SyncEngine.OBJECT_SUBSCRIPTION, 11, folderId = 1, name = "Science feed", rev = 1),
                    SyncObject(SyncEngine.OBJECT_SUBSCRIPTION, 12, folderId = 2, name = "Books feed", rev = 1),
                ),
            ),
            states = mapOf(2L to read),
            readerSettings = ReaderSettings(showOnlyUnread = true),
        ))
        for ((folder, expected, other) in listOf(
            Triple("Science", "New science article", "New books article"),
            Triple("Books", "New books article", "New science article"),
            Triple("Science", "New science article", "New books article"),
        )) {
            openDrawer()
            compose.onNodeWithText(folder).performClick()
            compose.onNodeWithText(expected).assertIsDisplayed()
            compose.onNodeWithText(other).assertDoesNotExist()
            compose.onNodeWithText("Read science article").assertDoesNotExist()
        }
    }
}
