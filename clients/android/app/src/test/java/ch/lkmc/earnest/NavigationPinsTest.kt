package ch.lkmc.earnest

import android.content.Context
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsNotSelected
import androidx.compose.ui.test.assertIsSelected
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isSelectable
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performScrollToKey
import androidx.compose.ui.test.performScrollToNode
import androidx.lifecycle.viewmodel.compose.viewModel
import androidx.test.core.app.ApplicationProvider
import ch.lkmc.earnest.core.CachedEntry
import ch.lkmc.earnest.core.Revision
import ch.lkmc.earnest.core.SyncEngine
import ch.lkmc.earnest.core.SyncObject
import ch.lkmc.earnest.core.SyncSnapshot
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w320dp-h800dp")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class NavigationPinsTest {
    @get:Rule val compose = createComposeRule()
    private val context get() = ApplicationProvider.getApplicationContext<Context>()
    private val folder = FeedSelection.Folder(7)
    private val feed = FeedSelection.Subscription(7)
    private val objects = listOf(
        SyncObject(SyncEngine.OBJECT_FOLDER, 7, name = "Science", rev = 1),
        SyncObject(SyncEngine.OBJECT_SUBSCRIPTION, 7, folderId = 7, name = "Astronomy", rev = 1),
        SyncObject(SyncEngine.OBJECT_SUBSCRIPTION, 8, folderId = 7, name = "Biology", rev = 1),
        SyncObject(SyncEngine.OBJECT_SUBSCRIPTION, 9, name = "Cooking", rev = 1),
    )

    @Test fun pinsKeepTheirOrderAndBelongToOneAccountAndGeneration() {
        fun load() = NavigationPins(context, "account", "gen")
        val pins = load()
        // A floating-point round trip would lose the last bit of this ID.
        val large = FeedSelection.Subscription(9_007_199_254_740_993L)
        pins.toggle(large)
        pins.toggle(feed)
        pins.toggle(folder)
        pins.toggle(FeedSelection.All)
        pins.toggle(FeedSelection.Folder(0))
        assertEquals(listOf(large, feed, folder), load().items.toList())
        assertTrue(NavigationPins(context, "other", "gen").items.isEmpty())
        assertTrue(NavigationPins(context, "account", "restored").items.isEmpty())
        load().toggle(feed)
        assertEquals(listOf(large, folder), load().items.toList())
        for (unavailable in listOf(NavigationPins(context, null, "gen"), NavigationPins(context, "account", ""))) {
            unavailable.toggle(folder)
            assertTrue(unavailable.items.isEmpty())
        }
    }

    @Test fun pinsFollowRenamesAndIgnoreMissingOrDeletedSources() {
        val pins = linkedSetOf(feed, folder, FeedSelection.Folder(8), FeedSelection.Subscription(8))
        val snapshot = objects.map {
            when (it.kind to it.id) {
                SyncEngine.OBJECT_SUBSCRIPTION to 7L -> it.copy(name = "Space", folderId = 0)
                SyncEngine.OBJECT_SUBSCRIPTION to 8L -> it.copy(deleted = true)
                else -> it
            }
        }
        assertTrue(pinnedSources(pins, emptyList()).isEmpty())
        val live = pinnedSources(pins, snapshot)
        assertEquals(listOf(feed, folder), live.keys.toList())
        assertEquals(listOf("Space", "Science"), live.values.map { it.name })
    }

    private fun show() {
        val state = UiState(
            accountKey = "reader",
            snapshot = SyncSnapshot(
                Revision("generation", 1),
                objects = objects,
                entries = listOf(
                    CachedEntry(1, subscriptionId = 7, seq = 1, title = "Moon"),
                    CachedEntry(2, subscriptionId = 8, seq = 2, title = "Plants"),
                    CachedEntry(3, subscriptionId = 9, seq = 3, title = "Recipes"),
                ),
            ),
        )
        compose.setContent {
            EarnestTheme(ThemeSetting.LIGHT) {
                MainScaffold(
                    model = viewModel(), state = state, theme = ThemeSetting.LIGHT,
                    onThemeChange = {}, initialEntry = null, notificationId = null, intentDelivery = 0,
                    notificationsDenied = false, onRequestNotifications = {},
                )
            }
        }
    }

    private fun destination(name: String) = compose.onNode(
        hasText(name) and isSelectable() and !hasAnyAncestor(hasTestTag("reader-drawer")),
    )

    @Test fun addingAPinToAnAlreadyScrollingBarRevealsIt() {
        val pins = NavigationPins(context, "reader", "generation")
        pins.toggle(folder)
        pins.toggle(feed)
        show()
        compose.onNodeWithContentDescription("Folders and feeds").performClick()
        compose.onNodeWithContentDescription("Expand Science").performClick()
        compose.onNodeWithContentDescription("Pin Biology to navigation").performClick()
        compose.onNodeWithContentDescription("Close folders").performClick()
        destination("Biology").assertIsDisplayed().performClick()
        destination("Biology").assertIsSelected()
        compose.onNodeWithText("Plants").assertIsDisplayed()
        compose.onNodeWithText("Moon").assertDoesNotExist()
    }

    @Test fun drawerPinsOpenTheRightListsAndUnpinKeepsTheCurrentFeed() {
        show()
        compose.onNodeWithContentDescription("Folders and feeds").performClick()
        compose.onNodeWithContentDescription("Pin No folder to navigation").assertDoesNotExist()
        compose.onNodeWithContentDescription("Pin Science to navigation").performClick()
        compose.onNodeWithContentDescription("Expand Science").performClick()
        compose.onNodeWithContentDescription("Pin Astronomy to navigation").performClick()
        compose.onNodeWithContentDescription("Close folders").performClick()
        destination("Astronomy").assertIsDisplayed()
        destination("Science").performScrollTo().assertIsDisplayed().performClick()
        destination("Science").assertIsSelected()
        destination("Articles").assertIsNotSelected()
        compose.onNodeWithText("Plants").assertIsDisplayed()
        compose.onNodeWithText("Moon").assertIsDisplayed()
        compose.onNodeWithText("Recipes").assertDoesNotExist()
        destination("Astronomy").performScrollTo().assertIsDisplayed().performClick()
        destination("Astronomy").assertIsSelected()
        destination("Science").assertIsNotSelected()
        compose.onNodeWithText("Moon").assertIsDisplayed()
        compose.onNodeWithText("Plants").assertDoesNotExist()
        compose.onNodeWithContentDescription("Folders and feeds").performClick()
        compose.onNodeWithContentDescription("Unpin Astronomy from navigation").performClick()
        compose.onNodeWithContentDescription("Close folders").performClick()
        destination("Astronomy").assertDoesNotExist()
        destination("Articles").assertIsSelected()
        compose.onNodeWithText("Moon").assertIsDisplayed()
        compose.onNodeWithText("Plants").assertDoesNotExist()
        destination("Articles").performClick()
        compose.onNodeWithText("Recipes").assertIsDisplayed()
    }

    private val feedsList get() = compose.onNode(hasScrollToIndexAction() and !hasTestTag("reader-drawer"))

    private fun openFeedOptions() {
        val options = hasContentDescription("Feed options for Astronomy")
        feedsList.performScrollToNode(options)
        compose.onNode(options).performClick()
    }

    @Test
    @Config(sdk = [35], qualifiers = "w840dp-h360dp")
    fun feedsCanPinAndUnpinOnAShortRail() {
        show()
        destination("Feeds").performClick()
        // Keep the heading clear of the floating Subscribe button.
        feedsList.performScrollToKey("heading-folder-7")
        compose.onNode(
            hasContentDescription("Pin Science to navigation") and !hasAnyAncestor(hasTestTag("reader-drawer")),
        ).performClick()
        destination("Science").assertExists()
        openFeedOptions()
        compose.onNodeWithText("Pin to navigation").performClick()
        destination("Astronomy").assertIsDisplayed().performClick()
        destination("Astronomy").assertIsSelected()
        compose.onNodeWithText("Moon").assertIsDisplayed()
        destination("Feeds").performScrollTo().performClick()
        openFeedOptions()
        compose.onNodeWithText("Unpin from navigation").performClick()
        destination("Astronomy").assertDoesNotExist()
        destination("Science").performScrollTo().performClick()
        destination("Science").assertIsSelected()
        destination("Front page").performScrollTo().assertIsDisplayed().performClick()
        destination("Front page").assertIsSelected()
    }
}
