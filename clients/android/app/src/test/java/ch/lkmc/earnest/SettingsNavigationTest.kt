package ch.lkmc.earnest

import android.app.Application
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isDialog
import androidx.compose.ui.test.isPopup
import androidx.compose.ui.test.onLast
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onAllNodesWithContentDescription
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.test.core.app.ApplicationProvider
import ch.lkmc.earnest.core.ReaderSettings
import ch.lkmc.earnest.core.LlmSettings
import ch.lkmc.earnest.core.Revision
import ch.lkmc.earnest.core.SyncSnapshot
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class SettingsNavigationTest {
    @get:Rule val compose = createComposeRule()

    private fun openSettings(dirty: Boolean, error: String? = null, restoreFailed: Boolean = false) {
        val sessions = object : SessionStore {
            override fun current(): AuthenticatedSession? = null
            override fun clearToken() = Unit
            override fun clearToken(expected: AuthenticatedSession) = false
        }
        val model = AppViewModel(ApplicationProvider.getApplicationContext<Application>(), sessions) {
            error("This navigation fixture must not make network requests")
        }
        val loaded = ReaderSettings()
        val state = UiState(
            error = error,
            restoreFailed = restoreFailed,
            snapshot = SyncSnapshot(Revision("navigation-test", 1)),
            llmSettingsUi = LlmSettingsUi(loaded = LlmSettings()),
            readerSettingsUi = ReaderSettingsUi(
            loaded = loaded,
            draft = if (dirty) loaded.copy(todayDecayDays = 3) else null,
        ))
        compose.setContent {
            EarnestTheme(ThemeSetting.LIGHT) {
                MainScaffold(model, state, ThemeSetting.LIGHT, {}, null, null, 0, false, {})
            }
        }
        compose.onNodeWithContentDescription("More options").performClick()
        compose.onNode(hasText("Settings") and hasAnyAncestor(isPopup())).performClick()
    }

    @Test fun backFromTheCompleteSettingsScreenProtectsUnsavedChanges() {
        openSettings(dirty = true)
        // The app toolbar is last in the semantics tree and used to bypass
        // the guard owned by the settings screen beneath it.
        compose.onAllNodesWithContentDescription("Back").onLast().performClick()
        compose.onNodeWithText("Discard unsaved changes?").assertIsDisplayed()
        compose.onNodeWithText("Keep editing").performClick()
        compose.onNodeWithText("Reading & appearance").assertIsDisplayed()
        compose.onAllNodesWithContentDescription("Back").onLast().performClick()
        compose.onNode(hasText("Discard") and hasAnyAncestor(isDialog())).performClick()
        compose.onNodeWithContentDescription("Folders and feeds").assertIsDisplayed()
    }

    @Test fun aFailedCacheRestoreOffersARefreshInSettings() {
        // Settings has no refresh control of its own, so the error banner carries one.
        openSettings(dirty = false, error = "Could not restore the account cache. Refresh to try again.", restoreFailed = true)
        compose.onNodeWithText("Could not restore the account cache. Refresh to try again.").assertIsDisplayed()
        compose.onNodeWithText("Refresh").assertIsDisplayed()
    }

    @Test fun anOrdinaryErrorOffersNoRefreshInSettings() {
        openSettings(dirty = false, error = "Could not save the action.")
        compose.onNodeWithText("Could not save the action.").assertIsDisplayed()
        compose.onNodeWithText("Refresh").assertDoesNotExist()
    }

    @Test fun changingSectionsBringsTheNewSectionsFirstControlsIntoView() {
        openSettings(dirty = false)
        compose.onNodeWithText("AI", substring = false).performClick()
        compose.onNodeWithText("Model pricing").performScrollTo().assertIsDisplayed()
        compose.onNodeWithText("Reading & appearance").performClick()
        compose.onNodeWithText("Reading mode").assertIsDisplayed()
    }

    @Test fun settingsHasOneBackAndNoUnguardedReaderNavigation() {
        openSettings(dirty = false)
        compose.onAllNodesWithContentDescription("Back").assertCountEquals(1)
        compose.onNodeWithContentDescription("Search").assertDoesNotExist()
        compose.onNodeWithText("Kept").assertDoesNotExist()
        compose.onNodeWithText("Saved").assertDoesNotExist()
        compose.onNodeWithContentDescription("Back").performClick()
        compose.onNodeWithText("Discard unsaved changes?").assertDoesNotExist()
        compose.onNodeWithContentDescription("Folders and feeds").assertIsDisplayed()
    }
}
