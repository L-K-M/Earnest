package ch.lkmc.earnest

import androidx.compose.foundation.text.TextAutoSize
import androidx.compose.material3.LocalTextStyle
import androidx.compose.ui.unit.sp
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.add
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.relocation.BringIntoViewRequester
import androidx.compose.foundation.relocation.bringIntoViewRequester
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExperimentalMaterial3ExpressiveApi
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.LargeFlexibleTopAppBar
import androidx.compose.material3.LoadingIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ShortNavigationBarItemDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.material3.TopAppBarScrollBehavior
import androidx.compose.material3.adaptive.navigationsuite.NavigationSuiteItem
import androidx.compose.material3.adaptive.navigationsuite.NavigationSuiteType
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import ch.lkmc.earnest.core.SyncObject
import ch.lkmc.earnest.core.iconUrl

/** A large title that collapses, or one pinned row where height is scarce. */
internal enum class BarSize { LARGE, SMALL }

internal data class ScreenTitle(val title: String, val subtitle: String? = null)

internal enum class BarNavigation { DRAWER, BACK }

/** The app's own commands, offered wherever you are outside Settings. */
internal data class AppOptions(
    val theme: ThemeSetting,
    val onThemeChange: (ThemeSetting) -> Unit,
    val onSettings: () -> Unit,
    val onSignOut: () -> Unit,
    /** Present only while Android withholds the notification permission. */
    val onEnableNotifications: (() -> Unit)?,
)

/** What the bar offers at its end. */
internal data class BarActions(
    val options: AppOptions,
    /** Null on Search itself. */
    val onSearch: (() -> Unit)?,
    /** Null on Search, and where the screen carries its own refresh, as the front page does. */
    val onRefresh: (() -> Unit)?,
    val refreshing: Boolean,
)

@OptIn(ExperimentalMaterial3Api::class, ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun EarnestTopBar(
    title: ScreenTitle,
    size: BarSize,
    navigation: BarNavigation,
    onNavigation: () -> Unit,
    actions: BarActions,
    scrollBehavior: TopAppBarScrollBehavior?,
) {
    val scheme = MaterialTheme.colorScheme
    val colors = TopAppBarDefaults.topAppBarColors(containerColor = scheme.surface, scrolledContainerColor = scheme.surface)
    val navigationButton = @Composable {
        when (navigation) {
            BarNavigation.DRAWER -> ActionIconButton(EarnestIcons.Menu, "Folders and feeds", onNavigation)
            BarNavigation.BACK -> ActionIconButton(EarnestIcons.Back, "Back", onNavigation)
        }
    }
    val barInsets = TopAppBarDefaults.windowInsets.add(BarInset)
    when (size) {
        BarSize.LARGE -> LargeFlexibleTopAppBar(
            title = { BarTitle(title.title, maxLines = 2) },
            subtitle = title.subtitle?.let { subtitle ->
                { Text(subtitle, style = MaterialTheme.typography.bodyMedium, maxLines = 1, overflow = TextOverflow.Ellipsis) }
            },
            navigationIcon = navigationButton,
            actions = { BarActionButtons(actions) },
            colors = colors,
            windowInsets = barInsets,
            scrollBehavior = scrollBehavior,
        )
        BarSize.SMALL -> TopAppBar(
            title = { SmallBarTitle(title.title) },
            navigationIcon = navigationButton,
            actions = { BarActionButtons(actions) },
            colors = colors,
            windowInsets = barInsets,
        )
    }
}

// A bar lays out 16dp from its edge; this brings it to the 20dp content gutter.
private val BarInset = WindowInsets(left = ReaderSpace.gutter - ReaderSpace.md, right = ReaderSpace.gutter - ReaderSpace.md)

@Composable
private fun BarTitle(text: String, maxLines: Int) {
    Text(text, maxLines = maxLines, overflow = TextOverflow.Ellipsis, modifier = Modifier.semantics { heading() })
}

/** A one-line title shares its row with the actions, so it stops growing before it truncates. */
@Composable
private fun SmallBarTitle(text: String) {
    val density = LocalDensity.current
    val titleDensity = Density(density.density, density.fontScale.coerceAtMost(BAR_TITLE_MAX_FONT_SCALE))
    val style = LocalTextStyle.current
    CompositionLocalProvider(LocalDensity provides titleDensity) {
        Text(
            text,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            autoSize = TextAutoSize.StepBased(minFontSize = BarTitleMinSize, maxFontSize = style.fontSize),
            modifier = Modifier.semantics { heading() },
        )
    }
}

private const val BAR_TITLE_MAX_FONT_SCALE = 1.15f
private val BarTitleMinSize = 16.sp

@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
private fun BarActionButtons(actions: BarActions) {
    actions.onSearch?.let { ActionIconButton(EarnestIcons.Search, "Search", it) }
    actions.onRefresh?.let { refresh ->
        if (actions.refreshing) {
            Box(Modifier.size(TouchTarget).semantics { contentDescription = "Refreshing" }, contentAlignment = Alignment.Center) {
                LoadingIndicator(Modifier.size(28.dp))
            }
        } else {
            ActionIconButton(EarnestIcons.Refresh, "Refresh", refresh)
        }
    }
    OverflowMenu(actions.options)
}

@Composable
private fun OverflowMenu(options: AppOptions) {
    var open by remember { mutableStateOf(false) }
    var choosingTheme by remember { mutableStateOf(false) }
    // The menu anchors to this Box, beside the button rather than inside the
    // button's content slot.
    Box {
        ActionIconButton(EarnestIcons.More, "More options", { open = true })
        AppMenu(open, { open = false }) {
            AppOptionItems(options, dismiss = { open = false }, chooseTheme = { choosingTheme = true })
        }
    }
    if (choosingTheme) AppThemeChooser(options) { choosingTheme = false }
}

/** [AppOptions] as menu items. The menu's owner shows [AppThemeChooser], which outlives the menu. */
@Composable
internal fun AppOptionItems(options: AppOptions, dismiss: () -> Unit, chooseTheme: () -> Unit) {
    fun choose(action: () -> Unit): () -> Unit = {
        dismiss()
        action()
    }
    AppMenuItem("Theme", choose(chooseTheme), EarnestIcons.Theme, supporting = options.theme.label)
    options.onEnableNotifications?.let {
        AppMenuItem("Enable notifications", choose(it), EarnestIcons.Bell)
    }
    AppMenuItem("Settings", choose(options.onSettings), EarnestIcons.Settings)
    HorizontalDivider(Modifier.padding(vertical = ReaderSpace.xxs))
    AppMenuItem("Sign out", choose(options.onSignOut), EarnestIcons.SignOut, role = MenuRole.DESTRUCTIVE)
}

@Composable
internal fun AppThemeChooser(options: AppOptions, onDismiss: () -> Unit) {
    ThemeDialog(
        current = options.theme,
        onDismiss = onDismiss,
        onSelect = { setting ->
            onDismiss()
            options.onThemeChange(setting)
        },
    )
}

private const val MAX_FIXED_BAR_ITEMS = 5
private val ScrollingItemWidth = 72.dp

/** Keep the four built-ins and every pin reachable even in a short landscape window. */
@Composable
internal fun PrimaryNavigation(
    view: View,
    selection: FeedSelection,
    pins: Map<FeedSelection, SyncObject>,
    type: NavigationSuiteType,
    onView: (View) -> Unit,
    onFeed: (FeedSelection) -> Unit,
) {
    val rail = type == NavigationSuiteType.WideNavigationRailCollapsed || type == NavigationSuiteType.WideNavigationRailExpanded
    val scrollBar = !rail && primaryDestinations.size + pins.size > MAX_FIXED_BAR_ITEMS
    val scroll = rememberScrollState()
    val activePin = selection.takeIf { view == View.ALL && it in pins }
    val activeItem = remember { BringIntoViewRequester() }
    var previousCount by remember { mutableIntStateOf(pins.size) }

    // Show the result of pinning without navigating away from the current list.
    // Selecting through the drawer should also reveal the corresponding item.
    LaunchedEffect(view.primary, activePin, type, pins.size) {
        val added = pins.size > previousCount
        previousCount = pins.size
        if (scrollBar || (rail && pins.isNotEmpty())) {
            // The scroll range still belongs to the previous layout during recomposition.
            withFrameNanos { }
            if (added) scroll.animateScrollTo(scroll.maxValue) else activeItem.bringIntoView()
        }
    }

    fun itemModifier(selected: Boolean): Modifier {
        val size = if (scrollBar) Modifier.width(ScrollingItemWidth) else Modifier
        return if (selected) size.bringIntoViewRequester(activeItem) else size
    }

    @Composable
    fun Destinations() {
        for (place in primaryDestinations) {
            val selected = view.primary == place && activePin == null
            DestinationItem(
                label = place.navigationLabel,
                selected = selected,
                type = type,
                tone = place.tone?.invoke(LocalTones.current) ?: MaterialTheme.colorScheme.primary,
                onClick = { onView(place) },
                modifier = itemModifier(selected),
            ) { Icon(place.navigationIcon(selected), contentDescription = null) }
        }
        pins.forEach { (pin, source) ->
            key(pin) {
                val selected = pin == activePin
                val folder = pin is FeedSelection.Folder
                DestinationItem(
                    label = source.name.ifBlank { if (folder) "Untitled folder" else "Untitled feed" },
                    selected = selected,
                    type = type,
                    tone = LocalTones.current.green,
                    onClick = { onFeed(pin) },
                    modifier = itemModifier(selected),
                ) {
                    if (folder) {
                        Icon(if (selected) EarnestIcons.FolderSelected else EarnestIcons.Folder, contentDescription = null)
                    } else {
                        FeedAvatar(source.name, remember(source.raw) { source.iconUrl() }, size = 24.dp)
                    }
                }
            }
        }
    }

    when {
        rail && pins.isNotEmpty() -> Column(
            Modifier.verticalScroll(scroll),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(ReaderSpace.xs),
        ) { Destinations() }
        scrollBar -> Row(
            Modifier.fillMaxWidth().horizontalScroll(scroll),
            horizontalArrangement = Arrangement.Center,
        ) { Destinations() }
        else -> Destinations()
    }
}

/** One destination in the bottom bar or the rail. */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
private fun DestinationItem(
    label: String,
    selected: Boolean,
    type: NavigationSuiteType,
    tone: Color,
    onClick: () -> Unit,
    modifier: Modifier,
    icon: @Composable () -> Unit,
) {
    val scheme = MaterialTheme.colorScheme
    val colors = toneColors(scheme, tone)
    val density = LocalDensity.current
    val labelDensity = Density(density.density, density.fontScale.coerceAtMost(BAR_LABEL_MAX_FONT_SCALE))
    NavigationSuiteItem(
        selected = selected,
        onClick = onClick,
        navigationSuiteType = type,
        modifier = modifier,
        icon = icon,
        label = {
            CompositionLocalProvider(LocalDensity provides labelDensity) {
                Text(label, textAlign = TextAlign.Center, maxLines = 2, overflow = TextOverflow.Ellipsis)
            }
        },
        colors = ShortNavigationBarItemDefaults.colors(
            selectedIconColor = colors.ink,
            selectedTextColorTopIconPosition = scheme.onSurface,
            selectedTextColorStartIconPosition = colors.ink,
            selectedIndicatorColor = colors.container,
            unselectedIconColor = scheme.onSurfaceVariant,
            unselectedTextColor = scheme.onSurfaceVariant,
        ),
    )
}

/** Kept, Later and Done share the Saved destination; this moves between them. */
@Composable
internal fun SavedShelfSwitcher(selected: View, onSelect: (View) -> Unit) {
    ChoiceGroup(
        options = savedShelves,
        selected = selected,
        onSelect = onSelect,
        label = { it.label },
        icon = { if (it == selected) it.selectedIcon else it.icon },
        modifier = Modifier.padding(horizontal = ReaderSpace.md, vertical = ReaderSpace.xxs),
    )
}

@Composable
internal fun ThemeDialog(current: ThemeSetting, onDismiss: () -> Unit, onSelect: (ThemeSetting) -> Unit) {
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("Theme") },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState())) { ThemeOptions(current, onSelect) }
        },
        confirmButton = { QuietButton("Close", onDismiss) },
    )
}

/** The app's five themes, as the app bar's dialog and Settings both offer them. */
@Composable
internal fun ThemeOptions(current: ThemeSetting, onSelect: (ThemeSetting) -> Unit) {
    Column(Modifier.fillMaxWidth().selectableGroup()) {
        ThemeSetting.entries.forEach { setting ->
            OptionRow(
                label = setting.label,
                selected = setting == current,
                onSelect = { onSelect(setting) },
                leading = { ThemeSwatch(setting) },
            )
        }
    }
}

private val SwatchSize = 36.dp
private val SwatchInk = 12.dp

/** The paper and ink of a theme. System shows both of the ones it moves between. */
@Composable
private fun ThemeSwatch(setting: ThemeSetting) {
    Row(
        Modifier.size(SwatchSize).clip(CircleShape)
            .border(1.dp, MaterialTheme.colorScheme.outline, CircleShape),
    ) {
        val papers = if (setting == ThemeSetting.SYSTEM) listOf(ThemeSetting.LIGHT, ThemeSetting.DARK) else listOf(setting)
        papers.forEach { paper ->
            val preview = colorScheme(paper, systemDark = false)
            Box(
                Modifier.weight(1f).fillMaxHeight().background(preview.background),
                contentAlignment = Alignment.Center,
            ) {
                Box(Modifier.size(SwatchInk).background(preview.primary, CircleShape))
            }
        }
    }
}
