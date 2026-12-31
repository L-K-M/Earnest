package ch.lkmc.earnest

import android.app.Application
import androidx.compose.ui.graphics.ImageBitmap
import androidx.core.content.edit
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import ch.lkmc.earnest.core.Activity
import ch.lkmc.earnest.core.Annotation
import ch.lkmc.earnest.core.ApiException
import ch.lkmc.earnest.core.Content
import ch.lkmc.earnest.core.EarnestApi
import ch.lkmc.earnest.core.FrontPage
import ch.lkmc.earnest.core.FrontPagePeriod
import ch.lkmc.earnest.core.KeptImportReport
import ch.lkmc.earnest.core.LlmDiscoveredModel
import ch.lkmc.earnest.core.LlmModel
import ch.lkmc.earnest.core.LlmModelCapability
import ch.lkmc.earnest.core.LlmModelCheck
import ch.lkmc.earnest.core.LlmModelCheckInput
import ch.lkmc.earnest.core.LlmModelsInput
import ch.lkmc.earnest.core.LLM_MAX_CONFIGURED_MODELS
import ch.lkmc.earnest.core.LlmSettings
import ch.lkmc.earnest.core.LlmSettingsInput
import ch.lkmc.earnest.core.LlmTask
import ch.lkmc.earnest.core.LlmTaskMode
import ch.lkmc.earnest.core.LlmTaskRoute
import ch.lkmc.earnest.core.MAX_KEPT_IMPORT_BYTES
import ch.lkmc.earnest.core.MAX_OPML_IMPORT_BYTES
import ch.lkmc.earnest.core.OpmlSummary
import ch.lkmc.earnest.core.summarizeKeptImport
import ch.lkmc.earnest.core.summarizeOpml
import ch.lkmc.earnest.core.ReaderSettings
import ch.lkmc.earnest.core.ReadingMode
import ch.lkmc.earnest.core.RejectedOperation
import ch.lkmc.earnest.core.Revision
import ch.lkmc.earnest.core.State
import ch.lkmc.earnest.core.StateWrite
import ch.lkmc.earnest.core.SubscriptionBody
import ch.lkmc.earnest.core.SubscriptionPatch
import ch.lkmc.earnest.core.SyncEngine
import ch.lkmc.earnest.core.SyncSnapshot
import ch.lkmc.earnest.core.UnreadCounts
import ch.lkmc.earnest.db.BriefEntity
import ch.lkmc.earnest.db.ContentEntity
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.asCoroutineDispatcher
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.flow.updateAndGet
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.serialization.builtins.MapSerializer
import kotlinx.serialization.builtins.serializer
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonPrimitive
import java.time.Instant
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicLong
import java.util.concurrent.atomic.AtomicReference

data class UiState(
    val snapshot: SyncSnapshot = SyncSnapshot(Revision("", 0)),
    val principalId: Long = 0,
    val states: Map<Long, State> = emptyMap(),
    val cadences: Map<Long, String> = emptyMap(),
    val accountKey: String? = null,
    val cacheNotice: String? = null,
    /** The account cache failed to restore; the error banner offers a refresh, which retries it. */
    val restoreFailed: Boolean = false,
    val agentChanges: List<Activity> = emptyList(),
    val sessionAgentChanges: List<Activity> = emptyList(),
    val agentChangesError: String? = null,
    val briefs: List<BriefEntity> = emptyList(),
    val principals: Map<Long, String> = emptyMap(),
    val loading: Boolean = false,
    val error: String? = null,
    val rejected: List<RejectedOperation> = emptyList(),
    val expired: List<String> = emptyList(),
    val readerSettings: ReaderSettings = ReaderSettings(),
    val readerSettingsRev: Long = 0,
    val readerSettingsUi: ReaderSettingsUi = ReaderSettingsUi(),
    val llmSettingsUi: LlmSettingsUi = LlmSettingsUi(),
    val keptImport: KeptImportUi = KeptImportUi(),
    val opml: OpmlUi = OpmlUi(),
    val unreadCounts: UnreadCounts? = null,
    val unreadCountsSyncedAt: Long? = null,
    val unreadCountsError: String? = null,
    val frontPage: FrontPageUi = FrontPageUi(),
) {
    internal val initialSyncInProgress: Boolean
        get() = loading && snapshot.cursor.generation.isEmpty()
}

/**
 * The front page for the selected window. [page] is the visit's stable copy:
 * a background fetch that finds a newer revision records it in
 * [pendingRevision] and waits for an explicit refresh instead of reordering
 * the stories under the reader. [request] fences publications to the load
 * that owns them, like the reader-settings requests.
 */
data class FrontPageUi(
    val period: FrontPagePeriod = FrontPagePeriod.DAILY,
    val page: FrontPage? = null,
    val updatedAt: Long? = null,
    val loading: Boolean = false,
    val error: String? = null,
    val pendingRevision: String? = null,
    val pendingPage: FrontPage? = null,
    val request: Long = 0,
)

/**
 * The reader-preferences screen's draft and save state.
 *
 * [epoch] is the ownership epoch of the reset that published this state: a
 * login, logout, session expiry or restore stamps a fresh one, so a request
 * verified for an older scope can never publish into its replacement.
 * [loadRequest] and [saveRequest] identify the request that currently owns
 * each busy flag; final publications are fenced by that identity rather than
 * a shared counter a rejected or stale request could invalidate.
 */
data class ReaderSettingsUi(
    val loading: Boolean = false,
    val saving: Boolean = false,
    val error: String? = null,
    val success: Boolean = false,
    val draft: ReaderSettings? = null,
    val loaded: ReaderSettings? = null,
    val loadedRev: Long = 0,
    val conflict: ReaderSettings? = null,
    val frozen: FrozenReaderSettings? = null,
    val epoch: Long = 0,
    val loadRequest: Long = 0,
    val saveRequest: Long = 0,
    val countsRequest: Long = 0,
)

/** A save whose outcome is unknown; a retry must resend the identical body. */
data class FrozenReaderSettings(
    val settings: ReaderSettings,
    val opId: String,
)

/**
 * The LLM services screen's draft and save state. The server owns these
 * settings, so nothing here is cached, synced or persisted: a load fetches
 * them, a save replaces them, and the typed key material in the draft lives
 * only in this in-memory state. [epoch] is the ownership epoch stamped by a
 * login, logout, session expiry or identity change, so a request verified for
 * an older scope can never publish into its replacement.
 */
data class LlmSettingsUi(
    val loading: Boolean = false,
    val saving: Boolean = false,
    val error: String? = null,
    val success: Boolean = false,
    val draft: LlmSettingsDraft? = null,
    val loaded: LlmSettings? = null,
    val loadedRevision: Long = 0,
    val conflict: Boolean = false,
    val frozen: FrozenLlmSettings? = null,
    val discovery: LlmDiscoveryUi? = null,
    val catalogues: Map<Pair<Long, String>, List<LlmDiscoveredModel>> = emptyMap(),
    val check: LlmModelCheckUi? = null,
    val epoch: Long = 0,
    val loadRequest: Long = 0,
    val saveRequest: Long = 0,
    val checkRequest: Long = 0,
)

/**
 * The model-catalogue preview's transient state. Results are memory-only and
 * bound to the provider draft they were fetched with: [providerKey] is that
 * draft's fingerprint at dispatch, so a provider edit, reload, save,
 * sign-out or account change either drops the entry or stales the reply.
 * [request] identifies the in-flight fetch that owns [loading]. The typed
 * key never enters this state; only its fingerprint did, at dispatch.
 */
data class LlmDiscoveryUi(
    val providerIndex: Int,
    val providerKey: String,
    val revision: Long,
    val request: Long,
    val loading: Boolean = false,
    val models: List<LlmDiscoveredModel>? = null,
    val error: String? = null,
)

/**
 * One explicit model check. The result is memory-only and bound to the
 * provider draft, loaded revision and account epoch it was requested under;
 * a provider edit, reload, sign-out or account change drops it. Observed
 * geometry is applied to the draft by an explicit action, never persisted by
 * the check itself.
 */
data class LlmModelCheckUi(
    val providerIndex: Int,
    val providerKey: String,
    val revision: Long,
    val modelId: String,
    val capability: LlmModelCapability,
    val request: Long,
    val loading: Boolean = false,
    val result: LlmModelCheck? = null,
    val error: String? = null,
)

/**
 * The exact LLM save body and op ID an ambiguous failure must resend, plus
 * the draft it was built from so edits made during a retry stay dirty.
 */
data class FrozenLlmSettings(
    val input: LlmSettingsInput,
    val draft: LlmSettingsDraft,
)

/**
 * The starred-article import's transient state. The picked file's bytes stay
 * with the view model so the report's retry repeats the same import.
 */
data class KeptImportUi(
    val busy: Boolean = false,
    val error: String? = null,
    val report: KeptImportReport? = null,
)

/** The OPML import and export's transient state. */
data class OpmlUi(
    val busy: Boolean = false,
    val error: String? = null,
    val summary: OpmlSummary? = null,
)

/**
 * Publishes account-scoped reader state. Foreground and background writers
 * share the reload-through-flush critical section in [SessionCache].
 */
class AppViewModel internal constructor(
    application: Application,
    private val sessions: SessionStore,
    private val syncSignals: Flow<String> = SyncAccess.committed,
    private val readerDispatcher: CoroutineDispatcher = Dispatchers.IO,
    actionDispatcher: CoroutineDispatcher? = null,
    private val widgetRefresh: suspend (android.content.Context) -> Unit = { refreshWidgets(it) },
    private val apiFactory: (AuthenticatedSession) -> EarnestApi,
) : AndroidViewModel(application) {
    constructor(application: Application) : this(application, Secrets(application), apiFactory = {
        EarnestApi(it.identity.server, it.token)
    })

    /**
     * Reading actions execute on one thread in call order (see [queue]). The
     * executor is daemon so a ViewModel a test never clears cannot hold the
     * JVM open; [onCleared] closes it.
     */
    private val actionDispatcher: CoroutineDispatcher = actionDispatcher ?:
        java.util.concurrent.Executors.newSingleThreadExecutor { runnable ->
            Thread(runnable, "earnest-actions").apply { isDaemon = true }
        }.asCoroutineDispatcher()

    @Volatile private var account: SessionCache? = null
    @Volatile private var activeSession: AuthenticatedSession? = null
    @Volatile private var keptImportDocument: ByteArray? = null
    // The cadence this client last saved per subscription, so an undo can
    // leave one a later change replaced alone.
    private val savedCadence = java.util.concurrent.ConcurrentHashMap<Long, String>()
    private val mediaCache = MediaCache(getApplication())
    @Volatile private var mediaClient: Pair<AuthenticatedSession, EarnestApi>? = null
    private var sessionStartedAt = Instant.now()
    private var changesSince = Instant.EPOCH.toString()
    private val json = Json { ignoreUnknownKeys = true }
    private val flushScheduler by lazy {
        DebouncedFlush(viewModelScope, FLUSH_DEBOUNCE_MILLIS) { flushOutbox() }
    }

    private val _state = MutableStateFlow(UiState())
    val state: StateFlow<UiState> = _state.asStateFlow()

    // Reader-settings requests bind to the account, ownership epoch and
    // snapshot generation captured before dispatch. A logout, login or known
    // restore bumps the epoch, so a queued or in-flight request cannot publish
    // or write under a scope it was not verified for.
    private val readerEpoch = AtomicLong()
    private val readerLoadId = AtomicLong()
    private val readerSaveId = AtomicLong()
    private val readerCountsId = AtomicLong()
    // LLM services requests bind to the account and ownership epoch captured
    // before dispatch, like reader settings, but they never touch the
    // snapshot: the server is the only storage.
    private val llmEpoch = AtomicLong()
    // The stored session whose account cache last failed to restore. Without
    // it, a failed restore is indistinguishable from one still running, and
    // nothing would retry it: every action would report sign-in in progress.
    private val failedRestore = AtomicReference<AuthenticatedSession?>(null)
    // Counts account restores, so only the latest one publishes its failure.
    private val restoreAttempt = AtomicLong()
    private val llmLoadId = AtomicLong()
    private val llmSaveId = AtomicLong()
    private val llmDiscoveryId = AtomicLong()
    private val llmCheckId = AtomicLong()

    // Front-page requests bind to the account and an ownership epoch stamped
    // by a login, logout or session expiry, so a response cannot publish into
    // a replacement account's state.
    private val frontPageEpoch = AtomicLong()
    private val frontPageRequest = AtomicLong()

    internal val search = SearchModel(viewModelScope, unavailable = { accountUnavailableText("search did not run") }) {
        activeAccount("search did not run")?.let { (cache, session) ->
            val generation = _state.value.snapshot.cursor.generation
            SearchSession(
                api = apiFactory(session),
                isCurrent = { currentOrExpired(session, cache) && _state.value.snapshot.cursor.generation == generation },
                unauthorized = {
                    if (currentOrExpired(session, cache)) expireSessionIfCurrent(session)
                },
            )
        }
    }

    private val _loggedIn = MutableStateFlow(sessions.current() != null)
    val loggedIn: StateFlow<Boolean> = _loggedIn.asStateFlow()

    private val _sessionNotice = MutableStateFlow<String?>(null)
    val sessionNotice: StateFlow<String?> = _sessionNotice.asStateFlow()

    init {
        viewModelScope.launch {
            syncSignals.collect { key ->
                if (key == activeSession?.identity?.cacheKey) reloadFromCache()
            }
        }
        if (_loggedIn.value) onLoggedIn()
    }

    override fun onCleared() {
        readerEpoch.incrementAndGet()
        search.reset()
        flushScheduler.cancel()
        mediaCache.close()
        (actionDispatcher as? kotlinx.coroutines.ExecutorCoroutineDispatcher)?.close()
        super.onCleared()
    }

    /** Called only after /v1/me established the authenticated account. */
    fun onLoggedIn() {
        val epoch = readerEpoch.incrementAndGet()
        val llmEpochValue = llmEpoch.incrementAndGet()
        frontPageEpoch.incrementAndGet()
        if (activeSession?.identity != sessions.current()?.identity) clearFrontPageCache()
        search.reset()
        val attempt = restoreAttempt.incrementAndGet()
        failedRestore.set(null)
        account = null
        activeSession = null
        mediaClient = null
        keptImportDocument = null
        savedCadence.clear()
        _sessionNotice.value = null
        _state.value = UiState(
            readerSettingsUi = ReaderSettingsUi(epoch = epoch),
            llmSettingsUi = LlmSettingsUi(epoch = llmEpochValue),
        )
        viewModelScope.launch(Dispatchers.IO) {
            val session = sessions.current()
            if (session == null) {
                sessionExpired()
                return@launch
            }
            val cache = SessionCache(getApplication(), session.identity)
            try {
                cache.withEngine { syncEngine ->
                    if (sessions.current() != session || restoreAttempt.get() != attempt) return@withEngine
                    account = cache
                    activeSession = session
                    sessionStartedAt = Instant.now()
                    changesSince = cache.preferences.getString(SessionCache.KEY_CHANGES_SINCE, null)
                        ?.takeIf { runCatching { Instant.parse(it) }.isSuccess } ?: Instant.EPOCH.toString()
                    val changes = activitySince(cache.agentChanges(), Instant.parse(changesSince))
                    val restored = restoredState(syncEngine, session.identity.principalId)
                    search.invalidateForGeneration(restored.snapshot.cursor.generation)
                    _state.value = restored.copy(
                        loading = true,
                        accountKey = session.identity.cacheKey,
                        cacheNotice = if (cache.legacyCacheRetained) "An older cache is retained on this device. Its unsent actions need manual recovery because their account is unknown." else null,
                        briefs = cache.db.briefs().get(),
                        principals = cachedPrincipalNames(cache),
                        agentChanges = changes,
                        // The refresh launched below settles the notice. Until it
                        // finishes, a stale mark an earlier cycle left behind is
                        // not a failure of this one.
                        agentChangesError = null,
                        readerSettingsUi = ReaderSettingsUi(
                            loaded = restored.readerSettingsUi.loaded,
                            loadedRev = restored.readerSettingsRev,
                            epoch = epoch,
                        ),
                        llmSettingsUi = LlmSettingsUi(epoch = llmEpochValue),
                        unreadCounts = cache.cachedUnreadCounts(restored.snapshot.cursor.generation),
                        unreadCountsSyncedAt = cache.cachedUnreadCountsAt(restored.snapshot.cursor.generation),
                        frontPage = FrontPageUi().withCachedPage(cache),
                    )
                    _loggedIn.value = true
                }
            } catch (error: Exception) {
                // A newer sign-in or retry owns the state now; its own restore reports.
                if (restoreAttempt.get() != attempt) return@launch
                if (sessions.current() == session) {
                    // A failure after the handles were set (a later read or the
                    // flush) must not leave a half-restored account live: the
                    // retry only runs while no account is.
                    if (account === cache) {
                        account = null
                        activeSession = null
                    }
                    _state.value = UiState(
                        error = "${failureText("Could not restore the account cache", error).removeSuffix(".")}. $RESTORE_RETRY_HINT",
                        restoreFailed = true,
                        readerSettingsUi = ReaderSettingsUi(epoch = epoch),
                        llmSettingsUi = LlmSettingsUi(epoch = llmEpochValue),
                        frontPage = FrontPageUi(error = "Refresh to try loading the front page again."),
                    )
                    // Marked only after publishing, so a retry claimed from it
                    // cannot be overwritten by this failure.
                    failedRestore.set(session)
                    _loggedIn.value = true
                } else if (sessions.current() == null) {
                    sessionExpired()
                }
                return@launch
            }
            refresh()
        }
    }

    /**
     * Rebuilds the UI from the account cache after a background writer (the
     * periodic WorkManager sync) committed. Makes no network requests, so
     * signalling an unchanged cache only recomputes the same state.
     */
    private fun reloadFromCache() {
        viewModelScope.launch(Dispatchers.IO) {
            val cache = account ?: return@launch
            val session = activeSession ?: return@launch
            if (!isCurrent(session, cache)) return@launch
            cache.withEngine { engine ->
                if (!isCurrent(session, cache)) return@withEngine
                val restored = restoredState(engine, cache.identity.principalId)
                search.invalidateForGeneration(restored.snapshot.cursor.generation)
                // Generation changes are not revision changes: a restore drops
                // the draft and fences requests verified for the old baseline.
                val readerRestore = restored.snapshot.cursor.generation != _state.value.snapshot.cursor.generation
                val restoreEpoch = if (readerRestore) readerEpoch.incrementAndGet() else 0L
                val changes = cache.agentChanges()
                val changesStatus = cache.agentChangesStatus
                // update{} keeps the reload from clobbering a concurrent
                // foreground write to the state flow.
                _state.update { previous -> previous.copy(
                    snapshot = restored.snapshot,
                    principalId = restored.principalId,
                    states = restored.states,
                    cadences = restored.cadences,
                    agentChanges = changes,
                    sessionAgentChanges = activitySince(changes, sessionStartedAt),
                    agentChangesError = agentChangesNotice(changesStatus, previous.agentChangesError),
                    briefs = cache.db.briefs().get(),
                    unreadCounts = cache.cachedUnreadCounts(restored.snapshot.cursor.generation),
                    unreadCountsSyncedAt = cache.cachedUnreadCountsAt(restored.snapshot.cursor.generation),
                    unreadCountsError = if (readerRestore) null else previous.unreadCountsError,
                    frontPage = previous.frontPage.withCachedPage(cache),
                ).withProjectedReader(restored, readerRestore, restoreEpoch) }
            }
        }
    }

    fun logout() {
        failedRestore.set(null)
        search.reset()
        frontPageEpoch.incrementAndGet()
        clearFrontPageCache()
        sessions.clearToken()
        activeSession = null
        mediaClient = null
        savedCadence.clear()
        account = null
        keptImportDocument = null
        _state.value = UiState(
            readerSettingsUi = ReaderSettingsUi(epoch = readerEpoch.incrementAndGet()),
            llmSettingsUi = LlmSettingsUi(epoch = llmEpoch.incrementAndGet()),
        )
        _loggedIn.value = false
        // The widget reads the session at draw time, but nothing redraws it on
        // its own while signed out: without this the previous account's
        // headlines stay on the home screen.
        viewModelScope.launch { widgetRefresh(getApplication()) }
    }

    /** Pulls change pages, flushes the outbox and refreshes the cached briefs. */
    fun refresh() {
        viewModelScope.launch(Dispatchers.IO) {
            if (retryFailedRestore()) return@launch
            val (cache, session) = activeAccount("the refresh did not run") ?: return@launch
            _state.update { current -> current.copy(loading = true, error = null) }
            try {
                val api = apiFactory(session)
                val synced = cache.withSync(api) { repository ->
                    if (!currentOrExpired(session, cache)) return@withSync null
                    cache.markAgentChangesStale()
                    val rejected = repository.pull() + repository.flush()
                    val expired = repository.expire(Instant.now()).map { it.operation.opId }
                    // The agent-changes cursor must advance under the sync lock:
                    // a concurrent worker cycle outside it could write an older one.
                    val changes = optionalMetadata { cache.refreshAgentChanges(api, changesSince) }
                    changes.getOrNull()?.let {
                        cache.preferences.edit {
                            putString(SessionCache.KEY_CHANGES_SINCE, sessionStartedAt.toString())
                        }
                    }
                    Triple(rejected, expired, changes)
                } ?: return@launch
                val (rejected, expired, changesResult) = synced
                val briefs = optionalMetadata { api.todaysBriefs() }.getOrNull()
                if (briefs != null) cacheBriefs(cache, briefs)
                val cached = briefs?.map { BriefEntity(it.principalId, it.value, it.rev) } ?: cache.db.briefs().get()
                val names = principalNames(api)
                savePrincipalNames(cache, names)
                cache.withEngine { syncEngine ->
                    if (!currentOrExpired(session, cache)) return@withEngine
                    val restored = restoredState(syncEngine, cache.identity.principalId)
                    search.invalidateForGeneration(restored.snapshot.cursor.generation)
                    val readerRestore = restored.snapshot.cursor.generation != _state.value.snapshot.cursor.generation
                    val restoreEpoch = if (readerRestore) readerEpoch.incrementAndGet() else 0L
                    val changes = changesResult.getOrNull() ?: _state.value.agentChanges
                    _state.update { current -> current.copy(
                        snapshot = restored.snapshot,
                        principalId = restored.principalId,
                        states = restored.states,
                        cadences = restored.cadences,
                        agentChanges = changes,
                        sessionAgentChanges = activitySince(changes, sessionStartedAt),
                        agentChangesError = changesResult.exceptionOrNull()?.let { failureText("Could not refresh agent changes", it) },
                        briefs = cached,
                        unreadCounts = cache.cachedUnreadCounts(restored.snapshot.cursor.generation),
                        unreadCountsSyncedAt = cache.cachedUnreadCountsAt(restored.snapshot.cursor.generation),
                        unreadCountsError = if (readerRestore) null else current.unreadCountsError,
                        principals = names.ifEmpty { cachedPrincipalNames(cache) },
                        rejected = rejected,
                        error = droppedOperationMessage(rejected, expired),
                        expired = expired,
                    ).withProjectedReader(restored, readerRestore, restoreEpoch) }
                }
                refreshUnreadCounts(cache, session)
                refreshWidgets(getApplication())
                backgroundFrontPage()
            } catch (error: ApiException) {
                if (!currentOrExpired(session, cache)) return@launch
                if (error.isUnauthorized && sessions.current() == session) {
                    // Clear only the session that failed: a login that completed
                    // concurrently must not lose its token or get signed out.
                    expireSessionIfCurrent(session)
                }
                val changesStatus = cache.agentChangesStatus
                _state.update { current -> current.copy(
                    error = failureText("Could not refresh", error),
                    agentChangesError = agentChangesNotice(changesStatus, current.agentChangesError),
                ) }
            } catch (error: kotlinx.coroutines.CancellationException) {
                throw error
            } catch (error: Exception) {
                if (currentOrExpired(session, cache)) {
                    val changesStatus = cache.agentChangesStatus
                    _state.update { current -> current.copy(
                        error = failureText("Could not refresh", error),
                        agentChangesError = agentChangesNotice(changesStatus, current.agentChangesError),
                    ) }
                }
            } finally {
                if (currentOrExpired(session, cache)) _state.update { current -> current.copy(loading = false) }
            }
        }
    }

    /**
     * Explicit load of the account's reader settings. Loading never mutates
     * the account snapshot; it only refreshes the presentation baseline. The
     * verified session, ownership epoch and generation are captured before
     * dispatch, so a result cannot publish under a scope it was not fetched
     * for, and a same-generation result older than the known revision cannot
     * regress it. A draft edited while the load is in flight is preserved.
     */
    fun loadReaderSettings() {
        val intent = _state.value
        val expected = intent.readerSettingsUi.epoch
        val (cache, session) = activeAccount("settings did not load") ?: return
        loadReaderSettings(expected, session, cache, intent.snapshot.cursor.generation)
    }

    /**
     * Dispatches a load for the scope the caller captured from the same state
     * as [expected]; the claim and every publication are fenced by the state-
     * resident epoch and request identity, never re-read from a replacement.
     */
    private fun loadReaderSettings(
        expected: Long,
        session: AuthenticatedSession,
        cache: SessionCache,
        generation: String,
        reset: Boolean = false,
    ) {
        val request = readerLoadId.incrementAndGet()
        publishReader(expected, session, cache, generation) {
            it.copy(readerSettingsUi = it.readerSettingsUi.copy(
                loading = true,
                error = null,
                success = if (reset) false else it.readerSettingsUi.success,
                loadRequest = request,
                draft = if (reset) null else it.readerSettingsUi.draft,
                conflict = if (reset) null else it.readerSettingsUi.conflict,
                frozen = if (reset) null else it.readerSettingsUi.frozen,
            ))
        }
        viewModelScope.launch(readerDispatcher) {
            if (!loadOwner(session, cache, expected, request)) return@launch
            try {
                val settings = apiFactory(session).readerSettings()
                if (!loadOwner(session, cache, expected, request)) return@launch
                publishReader(expected, session, cache, generation, { it.loadRequest == request }) { current ->
                    val canonical = if (settings.rev > current.readerSettingsRev) settings else current.readerSettings
                    val canonicalRev = maxOf(settings.rev, current.readerSettingsRev)
                    val ui = current.readerSettingsUi
                    current.copy(
                        readerSettings = canonical,
                        readerSettingsRev = canonicalRev,
                        readerSettingsUi = ui.copy(
                            loading = false,
                            // A dirty draft keeps the baseline it was edited on.
                            loaded = if (ui.draft == null) canonical else ui.loaded,
                            loadedRev = if (ui.draft == null) canonicalRev else ui.loadedRev,
                            conflict = null,
                            success = false,
                        ),
                    )
                }
            } catch (error: ApiException) {
                if (!loadOwner(session, cache, expected, request)) return@launch
                if (error.isUnauthorized && sessions.current() == session) {
                    expireSessionIfCurrent(session)
                }
                publishReader(expected, session, cache, generation, { it.loadRequest == request }) {
                    it.copy(readerSettingsUi = it.readerSettingsUi.copy(loading = false, error = failureText("Could not load settings", error)))
                }
            } catch (error: kotlinx.coroutines.CancellationException) {
                throw error
            } catch (error: Exception) {
                if (loadOwner(session, cache, expected, request)) {
                    publishReader(expected, session, cache, generation, { it.loadRequest == request }) {
                        it.copy(readerSettingsUi = it.readerSettingsUi.copy(loading = false, error = failureText("Could not load settings", error)))
                    }
                }
            }
        }
    }

    /** Edits the draft; editing invalidates a frozen retry and keeps the conflict warning. */
    fun updateReaderSettingsDraft(transform: (ReaderSettings) -> ReaderSettings) {
        _state.update { current ->
            val ui = current.readerSettingsUi
            val base = ui.draft ?: ui.loaded ?: current.readerSettings
            val next = transform(base)
            val edited = next != base
            current.copy(
                readerSettingsUi = ui.copy(
                    draft = next,
                    frozen = if (edited) null else ui.frozen,
                    error = null,
                    success = false,
                ),
            )
        }
    }

    /** Closes the conflict warning without discarding the dirty draft. */
    fun dismissReaderSettingsConflict() {
        _state.update { it.copy(readerSettingsUi = it.readerSettingsUi.copy(conflict = null)) }
    }

    /** Discards the reader draft and returns to the loaded baseline. */
    fun discardReaderSettingsDraft() {
        _state.update { current ->
            current.copy(
                readerSettingsUi = current.readerSettingsUi.copy(
                    draft = null,
                    frozen = null,
                    conflict = null,
                    error = null,
                    success = false,
                ),
            )
        }
    }

    /** Discards the draft and loads the newest known settings (reload, not overwrite). */
    fun reloadReaderSettings() {
        val intent = _state.value
        val expected = intent.readerSettingsUi.epoch
        val (cache, session) = activeAccount("settings did not load") ?: return
        loadReaderSettings(expected, session, cache, intent.snapshot.cursor.generation, reset = true)
    }

    /**
     * Retries the ambiguous save with the identical frozen body and op ID.
     * The draft publication and the dispatch below share the scope captured
     * from the same state as the frozen body, so a reset in between cannot
     * lend the retry a replacement account's state.
     */
    fun retryReaderSettingsSave() {
        val intent = _state.value
        val ui = intent.readerSettingsUi
        val frozen = ui.frozen ?: return
        val expected = ui.epoch
        val generation = intent.snapshot.cursor.generation
        val (cache, session) = activeAccount("settings did not save") ?: return
        publishReader(expected, session, cache, generation) {
            it.copy(readerSettingsUi = it.readerSettingsUi.copy(draft = frozen.settings, error = null, success = false))
        }
        saveReaderSettings(frozen.settings, ui.loadedRev, frozen.opId, expected, session, cache, generation)
    }

    /**
     * Saves the draft. A draft older than the account's newest known revision
     * warns and reloads instead of overwriting. An ambiguous failure freezes
     * the exact body and op ID so [retryReaderSettingsSave] can resend it.
     *
     * The verified session, ownership epoch and snapshot generation are
     * captured before dispatch and the busy state is claimed atomically, so a
     * queued request cannot bind the captured draft to a later account. Every
     * await and publication is fenced; the acknowledgement is merged under the
     * captured generation and the canonical stored settings are published, so
     * an older acknowledgement can never regress a newer known revision.
     */
    fun saveReaderSettings() {
        val intent = _state.value
        val ui = intent.readerSettingsUi
        val expected = ui.epoch
        val generation = intent.snapshot.cursor.generation
        val (cache, session) = activeAccount("settings did not save") ?: return
        if (ui.loaded == null || generation.isEmpty()) {
            publishReader(expected, session, cache, generation) {
                it.copy(readerSettingsUi = it.readerSettingsUi.copy(error = "Sync or load your account settings before saving."))
            }
            return
        }
        val draft = ui.draft ?: ui.loaded
        val opId = (ui.frozen?.takeIf { it.settings == draft }?.opId)
            ?: "settings-${java.util.UUID.randomUUID()}"
        saveReaderSettings(draft, ui.loadedRev, opId, expected, session, cache, generation)
    }

    /**
     * Claims the busy flag atomically so a second save while one is active is
     * rejected before dispatch, then runs the request. [baseRev] is
     * the baseline the draft was edited on, captured from the same state as
     * the body. Every await, publication and the merge's flush is fenced by
     * the state-resident epoch and [saveRequest], so a rejected or stale
     * request can neither borrow a replacement scope nor invalidate a newer
     * owner's active request.
     */
    private fun saveReaderSettings(
        draft: ReaderSettings,
        baseRev: Long,
        opId: String,
        expected: Long,
        session: AuthenticatedSession,
        cache: SessionCache,
        generation: String,
    ) {
        val request = readerSaveId.incrementAndGet()
        val claimed = AtomicBoolean()
        publishReader(expected, session, cache, generation, { !it.saving && it.loaded != null && generation.isNotEmpty() }) {
            claimed.set(true)
            it.copy(readerSettingsUi = it.readerSettingsUi.copy(
                saving = true, error = null, success = false, conflict = null,
                frozen = FrozenReaderSettings(draft, opId), saveRequest = request,
            ))
        }
        if (!claimed.get()) return
        viewModelScope.launch(readerDispatcher) {
            if (!saveOwner(session, cache, expected, request)) return@launch
            try {
                val newer = cache.withEngine { engine ->
                    if (!saveOwner(session, cache, expected, request)) return@withEngine null
                    // Newer-known settings include a GET result, which is
                    // published to the state without touching the snapshot.
                    val knownRev = _state.value.readerSettingsRev
                    val stored = cache.readerSettings(engine)
                    when {
                        stored.rev > baseRev -> stored
                        knownRev > baseRev -> _state.value.readerSettings
                        else -> null
                    }
                }
                if (!saveOwner(session, cache, expected, request)) return@launch
                if (newer != null) {
                    publishReader(expected, session, cache, generation, { it.saveRequest == request }) {
                        it.copy(readerSettingsUi = it.readerSettingsUi.copy(
                            conflict = newer, saving = false, error = null, frozen = null,
                        ))
                    }
                    return@launch
                }
                val updated = apiFactory(session).updateReaderSettings(draft, opId)
                if (!saveOwner(session, cache, expected, request)) return@launch
                val canonical = cache.mergeReaderSettings(generation, updated) {
                    readerEpoch.get() == expected && isCurrent(session, cache) && _state.value.readerSettingsUi.let {
                        it.epoch == expected && it.saveRequest == request
                    }
                }
                if (!saveOwner(session, cache, expected, request)) return@launch
                if (canonical == null) {
                    // The snapshot was restored while the save was in flight;
                    // the new generation owns the baseline and the captured
                    // body must not be replayed against it.
                    publishReader(expected, session, cache, generation, { it.saveRequest == request }) {
                        it.copy(readerSettingsUi = it.readerSettingsUi.copy(
                            saving = false, frozen = null,
                            error = "The account settings were restored. Review them and save again.",
                        ))
                    }
                    return@launch
                }
                SyncAccess.committed.tryEmit(session.identity.cacheKey)
                publishReader(expected, session, cache, generation, { it.saveRequest == request }) { current ->
                    val settingsUi = current.readerSettingsUi
                    val editedDraft = settingsUi.draft?.takeIf { it != draft }
                    val needsReload = editedDraft != null && canonical != updated
                    current.copy(
                        readerSettings = canonical,
                        readerSettingsRev = canonical.rev,
                        readerSettingsUi = settingsUi.copy(
                            saving = false,
                            success = canonical == updated && editedDraft == null,
                            error = when {
                                needsReload -> "Newer settings are active. Reload before saving your draft."
                                canonical != updated -> "Newer settings are active. Review them before saving again."
                                else -> null
                            },
                            draft = editedDraft,
                            // A stale acknowledgement cannot rebase unsaved
                            // edits over fields changed by a newer writer.
                            loaded = if (needsReload) settingsUi.loaded else canonical,
                            loadedRev = if (needsReload) settingsUi.loadedRev else canonical.rev,
                            conflict = canonical.takeIf { needsReload },
                            frozen = null,
                        ),
                    )
                }
            } catch (error: ApiException) {
                if (!saveOwner(session, cache, expected, request)) return@launch
                // A 401 invalidates the token: never replay or publish the save.
                if (error.isUnauthorized) {
                    publishReader(expected, session, cache, generation, { it.saveRequest == request }) {
                        it.copy(readerSettingsUi = it.readerSettingsUi.copy(saving = false, frozen = null, error = failureText("Could not save settings", error)))
                    }
                    expireSessionIfCurrent(session)
                    return@launch
                }
                val deterministic = error.status in 400..499
                publishReader(expected, session, cache, generation, { it.saveRequest == request }) {
                    it.copy(readerSettingsUi = it.readerSettingsUi.copy(
                        saving = false,
                        frozen = if (deterministic) null else it.readerSettingsUi.frozen,
                        error = failureText("Could not save settings", error),
                    ))
                }
            } catch (error: kotlinx.coroutines.CancellationException) {
                throw error
            } catch (error: Exception) {
                if (saveOwner(session, cache, expected, request)) {
                    publishReader(expected, session, cache, generation, { it.saveRequest == request }) {
                        it.copy(readerSettingsUi = it.readerSettingsUi.copy(
                            saving = false,
                            frozen = it.readerSettingsUi.frozen,
                            error = failureText("Could not save settings", error),
                        ))
                    }
                }
            }
        }
    }

    /**
     * Explicit load of the server-managed LLM services settings. They are
     * never cached or synced, so every presentation loads them fresh. The
     * verified session and ownership epoch are captured before dispatch, so a
     * result cannot publish under an account it was not fetched for, and a
     * load older than the known revision cannot regress it. A draft edited
     * while the load is in flight is preserved.
     */
    fun loadLlmSettings() {
        val intent = _state.value
        val expected = intent.llmSettingsUi.epoch
        val (cache, session) = activeAccount("AI settings did not load") ?: return
        loadLlmSettings(expected, session, cache, reset = false)
    }

    /** Discards the draft and typed key material, then loads the newest settings. */
    fun reloadLlmSettings() {
        val intent = _state.value
        val expected = intent.llmSettingsUi.epoch
        val (cache, session) = activeAccount("AI settings did not load") ?: return
        loadLlmSettings(expected, session, cache, reset = true)
    }

    private fun loadLlmSettings(expected: Long, session: AuthenticatedSession, cache: SessionCache, reset: Boolean) {
        val request = llmLoadId.incrementAndGet()
        val draftToDiscard = _state.value.llmSettingsUi.draft
        // Reload must not erase a frozen save or race its returned revision.
        publishLlm(expected, session, cache, { !it.saving }) {
            it.copy(llmSettingsUi = it.llmSettingsUi.copy(
                loading = true,
                error = null,
                success = if (reset) false else it.llmSettingsUi.success,
                loadRequest = request,
                discovery = if (reset) null else it.llmSettingsUi.discovery,
                check = if (reset) null else it.llmSettingsUi.check,
            ))
        }
        viewModelScope.launch(readerDispatcher) {
            if (!loadLlmOwner(session, cache, expected, request)) return@launch
            try {
                val settings = apiFactory(session).llmSettings()
                if (!loadLlmOwner(session, cache, expected, request)) return@launch
                publishLlm(expected, session, cache, { it.loadRequest == request }) { current ->
                    val ui = current.llmSettingsUi
                    val canonical = if (settings.revision > ui.loadedRevision) settings else ui.loaded ?: settings
                    val canonicalRevision = maxOf(settings.revision, ui.loadedRevision)
                    val replaceDraft = reset && ui.draft == draftToDiscard
                    val replaceBaseline = ui.draft == null || replaceDraft
                    current.copy(
                        llmSettingsUi = ui.copy(
                            loading = false,
                            // A dirty draft keeps the baseline it was edited on.
                            loaded = if (replaceBaseline) canonical else ui.loaded,
                            loadedRevision = if (replaceBaseline) canonicalRevision else ui.loadedRevision,
                            catalogues = if (replaceBaseline) emptyMap() else ui.catalogues,
                            discovery = if (replaceBaseline && canonicalRevision != ui.loadedRevision) null else ui.discovery,
                            check = if (replaceBaseline && canonicalRevision != ui.loadedRevision) null else ui.check,
                            draft = if (replaceDraft) null else ui.draft,
                            frozen = if (replaceDraft) null else ui.frozen,
                            conflict = if (replaceBaseline) false else ui.conflict,
                            success = false,
                        ),
                    )
                }
            } catch (error: ApiException) {
                if (!loadLlmOwner(session, cache, expected, request)) return@launch
                if (error.isUnauthorized && sessions.current() == session) expireSessionIfCurrent(session)
                publishLlm(expected, session, cache, { it.loadRequest == request }) {
                    it.copy(llmSettingsUi = it.llmSettingsUi.copy(loading = false, error = failureText("Could not load AI settings", error)))
                }
            } catch (error: kotlinx.coroutines.CancellationException) {
                throw error
            } catch (error: Exception) {
                if (loadLlmOwner(session, cache, expected, request)) {
                    publishLlm(expected, session, cache, { it.loadRequest == request }) {
                        it.copy(llmSettingsUi = it.llmSettingsUi.copy(loading = false, error = failureText("Could not load AI settings", error)))
                    }
                }
            }
        }
    }

    /**
     * Edits the draft; editing invalidates a frozen retry. A 409 conflict
     * stays until Reload. Catalogue results bound to a provider draft are
     * discarded when that provider's fingerprint changed.
     */
    fun updateLlmSettingsDraft(transform: (LlmSettingsDraft) -> LlmSettingsDraft) {
        _state.update { current ->
            val ui = current.llmSettingsUi
            val base = ui.draft ?: ui.loaded?.toDraft() ?: return@update current
            val next = transform(base)
            val edited = next != base
            current.copy(
                llmSettingsUi = ui.copy(
                    draft = next,
                    frozen = if (edited) null else ui.frozen,
                    error = null,
                    success = false,
                    discovery = ui.discovery?.takeIf { it.stillValidFor(next.providers) },
                    catalogues = ui.catalogues.filterKeys { key ->
                        key.first == ui.loadedRevision && next.providers.any { it.discoveryFingerprint() == key.second }
                    },
                    check = ui.check?.takeIf { it.stillValidFor(next.providers, ui.loadedRevision) },
                ),
            )
        }
    }

    /**
     * Applies one catalogue selection to the draft. A model identity that is
     * already configured keeps its saved prices; a task context also routes
     * that task to the selection as a custom route. A configured row whose
     * saved metadata cannot serve the requested capability is only
     * completed from the explicit selection pane ([confirmCrossCapability]):
     * a quick selection leaves the draft untouched rather than silently
     * reusing unknown embedding geometry or inapplicable text prices as zero.
     * Nothing is persisted until an explicit Save.
     */
    fun selectLlmModel(
        providerIndex: Int,
        addition: LlmModel,
        task: LlmTask?,
        defaultKey: String? = null,
        confirmCrossCapability: Boolean = false,
    ) {
        updateLlmSettingsDraft { draft ->
            val provider = draft.providers.getOrNull(providerIndex) ?: return@updateLlmSettingsDraft draft
            val providerName = provider.routedName
            if (providerName.isEmpty() || provider.name != providerName ||
                (addition.provider.isNotEmpty() && addition.provider != providerName)) return@updateLlmSettingsDraft draft
            val scoped = if (addition.provider.isEmpty()) addition.copy(provider = providerName) else addition
            val capability = task?.requiredCapability()
                ?: defaultKey?.let { if (it == "embedding") LlmCapability.EMBEDDING else LlmCapability.CHAT }
                ?: if (scoped.dimensions > 0 || scoped.embeddingPer1m != "0") LlmCapability.EMBEDDING else LlmCapability.CHAT
            val identity = scoped.identity()
            val existing = draft.models.firstOrNull { it.identity() == identity }
            val merged: LlmModel
            val models: List<LlmModel>
            when {
                existing == null -> {
                    if (draft.models.size >= LLM_MAX_CONFIGURED_MODELS) return@updateLlmSettingsDraft draft
                    merged = scoped
                    models = draft.models + merged
                }
                // Saved rates are preserved: a selection never edits them.
                existing.usableFor(capability) -> {
                    merged = existing
                    models = draft.models
                }
                confirmCrossCapability -> {
                    merged = existing.completedFor(capability, scoped)
                    models = draft.models.map { if (it.identity() == identity) merged else it }
                }
                else -> return@updateLlmSettingsDraft draft
            }
            if (task == null && defaultKey == null) {
                return@updateLlmSettingsDraft draft.copy(models = models)
            }
            // A route or default is only written when the resolved row can
            // serve the capability; missing geometry is never free.
            val explicitlyConfirmed = (confirmCrossCapability || existing == null) && modelSettingsProblems(
                name = merged.name, input = merged.inputPer1m, output = merged.outputPer1m,
                embedding = merged.embeddingPer1m, dimensions = merged.dimensions.toString(),
                truncatable = merged.truncatable, supportsCustomDimensions = merged.supportsCustomDimensions,
                provider = merged.provider, knownEmbedding = null, taken = emptySet(), capability = capability,
            ).isEmpty()
            if (existing != null && !existing.usableFor(capability) && !explicitlyConfirmed) {
                return@updateLlmSettingsDraft draft
            }
            if (!merged.usableFor(capability) && !explicitlyConfirmed) return@updateLlmSettingsDraft draft
            val tasks = task?.let { selected ->
                draft.tasks.map {
                    if (it.task == selected.wireName) {
                        LlmTaskRoute(selected.wireName, merged.provider, merged.name, LlmTaskMode.CUSTOM)
                    } else {
                        it
                    }
                }
            } ?: draft.tasks
            val next = draft.copy(models = models, tasks = tasks)
            if (defaultKey == null) next else next.withDefaultModel(defaultKey, merged)
        }
    }

    /** Catalogue results stay valid only while the keyed provider draft is unchanged. */
    private fun LlmDiscoveryUi.stillValidFor(providers: List<LlmProviderDraft>): Boolean =
        providers.getOrNull(providerIndex)?.discoveryFingerprint() == providerKey

    /** A check is stale when the provider draft or loaded revision changed. */
    private fun LlmModelCheckUi.stillValidFor(providers: List<LlmProviderDraft>, revision: Long): Boolean =
        providers.getOrNull(providerIndex)?.discoveryFingerprint() == providerKey && this.revision == revision

    /**
     * The discovery entry still owns its provider's fingerprint and revision:
     * the request identity inside [publishLlm]'s owns-check plus this keeps a
     * late reply from publishing against an edited or replaced draft.
     */
    private fun LlmSettingsUi.discoveryCurrent(): Boolean {
        val entry = discovery ?: return false
        return entry.revision == loadedRevision && entry.stillValidFor((draft ?: loaded?.toDraft())?.providers.orEmpty())
    }

    private fun LlmSettingsUi.checkCurrent(): Boolean {
        val entry = check ?: return false
        return entry.request == checkRequest && entry.stillValidFor((draft ?: loaded?.toDraft())?.providers.orEmpty(), loadedRevision)
    }

    /**
     * Fetches one draft provider's model catalogue through the admin
     * no-store preview. The draft provider goes verbatim; including an
     * unsaved replacement key; under the same epoch and session guards as
     * every LLM request. Results land in [LlmSettingsUi.discovery] keyed to
     * the provider's fingerprint; a provider edit, reload, sign-out or
     * account change drops them. A 404 means the server predates discovery
     * and manual entry remains the fallback.
     */
    fun fetchLlmModels(providerIndex: Int, refresh: Boolean = false) {
        val intent = _state.value
        val ui = intent.llmSettingsUi
        val expected = ui.epoch
        val (cache, session) = activeAccount("model discovery did not run") ?: return
        val loaded = ui.loaded
        val draft = ui.draft ?: loaded?.toDraft()
        val provider = draft?.providers?.getOrNull(providerIndex)
        if (loaded == null || provider == null) {
            publishLlm(expected, session, cache) {
                it.copy(llmSettingsUi = it.llmSettingsUi.copy(error = "Load the AI settings before fetching models."))
            }
            return
        }
        val cached = ui.discovery
        if (!refresh && cached?.providerIndex == providerIndex && ui.discoveryCurrent() &&
            (cached.loading || cached.models != null && cached.error == null)) return
        val request = llmDiscoveryId.incrementAndGet()
        val catalogueKey = loaded.revision to provider.discoveryFingerprint()
        val cachedModels = ui.catalogues[catalogueKey]
        if (!refresh && cachedModels != null) {
            publishLlm(expected, session, cache) {
                it.copy(llmSettingsUi = it.llmSettingsUi.copy(
                    discovery = LlmDiscoveryUi(providerIndex, provider.discoveryFingerprint(), loaded.revision, request, models = cachedModels),
                ))
            }
            return
        }
        publishLlm(expected, session, cache) {
            it.copy(
                llmSettingsUi = it.llmSettingsUi.copy(
                    discovery = LlmDiscoveryUi(providerIndex, provider.discoveryFingerprint(), loaded.revision, request, loading = true),
                ),
            )
        }
        viewModelScope.launch(readerDispatcher) {
            if (!discoveryLlmOwner(session, cache, expected, request)) return@launch
            try {
                val input = LlmModelsInput(loaded.revision, provider.toInput())
                val results = apiFactory(session).discoverLlmModels(input, loaded)
                publishLlm(expected, session, cache, { it.discovery?.request == request && it.discoveryCurrent() }) { current ->
                    val entry = current.llmSettingsUi.discovery
                    current.copy(
                        llmSettingsUi = current.llmSettingsUi.copy(
                            discovery = entry?.copy(loading = false, models = results.models.orEmpty(), error = null),
                            catalogues = current.llmSettingsUi.catalogues + (catalogueKey to results.models.orEmpty()),
                        ),
                    )
                }
            } catch (error: ApiException) {
                if (!discoveryLlmOwner(session, cache, expected, request)) return@launch
                if (error.isUnauthorized && sessions.current() == session) {
                    expireSessionIfCurrent(session)
                    return@launch
                }
                val message = when {
                    error.status == 404 -> "This server does not support model discovery; add models manually."
                    error.isConflict -> "The saved settings changed on the server. Reload them, then fetch again."
                    else -> failureText("Could not fetch the model catalogue", error)
                }
                publishLlm(expected, session, cache, { it.discovery?.request == request && it.discoveryCurrent() }) { current ->
                    current.copy(
                        llmSettingsUi = current.llmSettingsUi.copy(
                            discovery = current.llmSettingsUi.discovery?.copy(loading = false, error = message),
                            conflict = current.llmSettingsUi.conflict || error.isConflict,
                        ),
                    )
                }
            } catch (error: IllegalArgumentException) {
                // Deterministic client-side validation: report, never retry.
                if (!discoveryLlmOwner(session, cache, expected, request)) return@launch
                publishLlm(expected, session, cache, { it.discovery?.request == request && it.discoveryCurrent() }) { current ->
                    current.copy(
                        llmSettingsUi = current.llmSettingsUi.copy(
                            discovery = current.llmSettingsUi.discovery?.copy(
                                loading = false,
                                error = error.message ?: "The provider is not valid.",
                            ),
                        ),
                    )
                }
            } catch (error: kotlinx.coroutines.CancellationException) {
                throw error
            } catch (error: Exception) {
                if (!discoveryLlmOwner(session, cache, expected, request)) return@launch
                publishLlm(expected, session, cache, { it.discovery?.request == request && it.discoveryCurrent() }) { current ->
                    current.copy(
                        llmSettingsUi = current.llmSettingsUi.copy(
                            discovery = current.llmSettingsUi.discovery?.copy(
                                loading = false,
                                error = failureText("Could not fetch the model catalogue", error),
                            ),
                        ),
                    )
                }
            }
        }
    }

    /** Dismisses the catalogue; a late reply finds no owning request and is dropped. */
    fun dismissLlmDiscovery() {
        _state.update { current ->
            current.copy(llmSettingsUi = current.llmSettingsUi.copy(
                discovery = current.llmSettingsUi.discovery?.takeIf { !it.loading && it.error == null },
            ))
        }
    }

    /**
     * Discards the LLM draft, its typed key material, the frozen retry and
     * the memory-only catalogue and check results, returning to the loaded
     * baseline.
     */
    fun discardLlmSettingsDraft() {
        if (_state.value.llmSettingsUi.conflict) {
            reloadLlmSettings()
            return
        }
        _state.update { current ->
            current.copy(
                llmSettingsUi = current.llmSettingsUi.copy(
                    draft = null,
                    frozen = null,
                    conflict = false,
                    error = null,
                    success = false,
                    discovery = null,
                    catalogues = emptyMap(),
                    check = null,
                ),
            )
        }
    }

    /**
     * Explicitly checks one draft model against its provider. The provider
     * may bill a fixed sample. The result stays in memory, bound to the
     * provider draft and loaded revision; observed geometry is applied to the
     * draft only by an explicit action. A 409 asks for a reload; a 404 means
     * an older server without checks.
     */
    @Synchronized
    fun checkLlmModel(providerIndex: Int, model: LlmModel, capability: LlmModelCapability) {
        val intent = _state.value
        val ui = intent.llmSettingsUi
        val expected = ui.epoch
        val (cache, session) = activeAccount("the model check did not run") ?: return
        val loaded = ui.loaded
        val draft = ui.draft ?: loaded?.toDraft()
        val provider = draft?.providers?.getOrNull(providerIndex)
        if (loaded == null || provider == null) {
            publishLlm(expected, session, cache) {
                it.copy(llmSettingsUi = it.llmSettingsUi.copy(error = "Load the AI settings before checking a model."))
            }
            return
        }
        if (ui.conflict) return
        if (ui.check?.let {
            it.loading && it.providerIndex == providerIndex && it.providerKey == provider.discoveryFingerprint() &&
                it.revision == loaded.revision && it.modelId == model.name && it.capability == capability
        } == true) return
        val request = llmCheckId.incrementAndGet()
        publishLlm(expected, session, cache) {
            it.copy(
                llmSettingsUi = it.llmSettingsUi.copy(
                    check = LlmModelCheckUi(
                        providerIndex,
                        provider.discoveryFingerprint(),
                        loaded.revision,
                        model.name,
                        capability,
                        request,
                        loading = true,
                    ),
                    checkRequest = request,
                ),
            )
        }
        viewModelScope.launch(readerDispatcher) {
            if (!checkLlmOwner(session, cache, expected, request)) return@launch
            try {
                val input = LlmModelCheckInput(loaded.revision, provider.toInput(), model, capability)
                val result = apiFactory(session).checkLlmModel(input, loaded)
                if (!checkLlmOwner(session, cache, expected, request)) return@launch
                publishLlm(expected, session, cache, { it.checkRequest == request && it.checkCurrent() }) { current ->
                    current.copy(
                        llmSettingsUi = current.llmSettingsUi.copy(
                            check = current.llmSettingsUi.check?.copy(loading = false, result = result, error = null),
                        ),
                    )
                }
            } catch (error: ApiException) {
                if (!checkLlmOwner(session, cache, expected, request)) return@launch
                if (error.isUnauthorized && sessions.current() == session) {
                    expireSessionIfCurrent(session)
                    return@launch
                }
                val message = when {
                    error.status == 404 -> "This server does not support model checks; configure the model manually."
                    error.isConflict -> "The saved settings changed on the server. Reload them, then check again."
                    else -> failureText("Could not check the model", error)
                }
                publishLlm(expected, session, cache, { it.checkRequest == request && it.checkCurrent() }) { current ->
                    current.copy(
                        llmSettingsUi = current.llmSettingsUi.copy(
                            check = current.llmSettingsUi.check?.copy(loading = false, error = message),
                            conflict = current.llmSettingsUi.conflict || error.isConflict,
                        ),
                    )
                }
            } catch (error: IllegalArgumentException) {
                // Deterministic client-side validation: report, never retry.
                if (!checkLlmOwner(session, cache, expected, request)) return@launch
                publishLlm(expected, session, cache, { it.checkRequest == request && it.checkCurrent() }) { current ->
                    current.copy(
                        llmSettingsUi = current.llmSettingsUi.copy(
                            check = current.llmSettingsUi.check?.copy(
                                loading = false,
                                error = error.message ?: "The model is not valid.",
                            ),
                        ),
                    )
                }
            } catch (error: kotlinx.coroutines.CancellationException) {
                throw error
            } catch (error: Exception) {
                if (!checkLlmOwner(session, cache, expected, request)) return@launch
                publishLlm(expected, session, cache, { it.checkRequest == request && it.checkCurrent() }) { current ->
                    current.copy(
                        llmSettingsUi = current.llmSettingsUi.copy(
                            check = current.llmSettingsUi.check?.copy(
                                loading = false,
                                error = failureText("Could not check the model", error),
                            ),
                        ),
                    )
                }
            }
        }
    }

    /**
     * Saves the draft as a whole-configuration replacement. The loaded
     * revision and a fresh op ID go out together; an ambiguous failure
     * freezes the exact body and op ID so [retryLlmSettingsSave] can resend
     * them unchanged, while a 409 keeps the draft and requires an explicit
     * Reload. Keys never leave the draft except in the request body, and the
     * draft is dropped on success.
     */
    fun saveLlmSettings() {
        val intent = _state.value
        val ui = intent.llmSettingsUi
        val expected = ui.epoch
        val (cache, session) = activeAccount("AI settings did not save") ?: return
        val loaded = ui.loaded
        if (loaded == null) {
            publishLlm(expected, session, cache) {
                it.copy(llmSettingsUi = it.llmSettingsUi.copy(error = "Load the AI settings before saving."))
            }
            return
        }
        if (ui.conflict) {
            publishLlm(expected, session, cache) {
                it.copy(llmSettingsUi = it.llmSettingsUi.copy(error = "Reload the AI settings before saving again."))
            }
            return
        }
        val draft = ui.draft ?: loaded.toDraft()
        val frozen = ui.frozen
        val candidate = try {
            draft.toInput(frozen?.input?.opId ?: newLlmOpId())
        } catch (error: IllegalArgumentException) {
            publishLlm(expected, session, cache) {
                it.copy(llmSettingsUi = it.llmSettingsUi.copy(error = error.message ?: "The AI settings are invalid."))
            }
            return
        }
        // Reuse the frozen op ID only when the draft is identical to the
        // frozen request; a changed draft needs a fresh intentional op ID.
        val input = if (frozen != null && frozen.input != candidate) candidate.copy(opId = newLlmOpId()) else candidate
        saveLlmSettings(input, draft, loaded, expected, session, cache)
    }

    /**
     * Retries the ambiguous save with the identical frozen body and op ID.
     * The dispatch shares the scope captured from the same state as the
     * frozen body, so a reset in between cannot lend the retry a replacement
     * account's state.
     */
    fun retryLlmSettingsSave() {
        val intent = _state.value
        val ui = intent.llmSettingsUi
        val frozen = ui.frozen ?: return
        val loaded = ui.loaded ?: return
        val expected = ui.epoch
        val (cache, session) = activeAccount("AI settings did not save") ?: return
        publishLlm(expected, session, cache) {
            it.copy(llmSettingsUi = it.llmSettingsUi.copy(error = null, success = false))
        }
        saveLlmSettings(frozen.input, frozen.draft, loaded, expected, session, cache)
    }

    private fun newLlmOpId(): String = "llm-settings-${java.util.UUID.randomUUID()}"

    /**
     * Claims the busy flag atomically so a second save while one is active is
     * rejected before dispatch, then runs the request. [loaded] is the
     * baseline the revision came from, captured from the same state as the
     * body. Every await and publication is fenced by the state-resident epoch
     * and [saveRequest], so a rejected or stale request can neither borrow a
     * replacement scope nor invalidate a newer owner's active request.
     */
    private fun saveLlmSettings(
        input: LlmSettingsInput,
        draft: LlmSettingsDraft,
        loaded: LlmSettings,
        expected: Long,
        session: AuthenticatedSession,
        cache: SessionCache,
    ) {
        val request = llmSaveId.incrementAndGet()
        val claimed = AtomicBoolean()
        publishLlm(expected, session, cache, { !it.saving && !it.loading && it.loaded != null }) {
            claimed.set(true)
            it.copy(llmSettingsUi = it.llmSettingsUi.copy(
                saving = true, error = null, success = false, conflict = false,
                frozen = FrozenLlmSettings(input, draft), saveRequest = request,
            ))
        }
        if (!claimed.get()) return
        viewModelScope.launch(readerDispatcher) {
            if (!saveLlmOwner(session, cache, expected, request)) return@launch
            try {
                val updated = apiFactory(session).updateLlmSettings(input, loaded)
                if (!saveLlmOwner(session, cache, expected, request)) return@launch
                publishLlm(expected, session, cache, { it.saveRequest == request }) { current ->
                    val ui = current.llmSettingsUi
                    // Edits made during the save stay dirty on the new baseline
                    // and require a reload before the next save.
                    val editedDraft = ui.draft?.takeIf { it != draft }
                    current.copy(
                        llmSettingsUi = ui.copy(
                            saving = false,
                            success = editedDraft == null,
                            error = if (editedDraft != null) "Your edits were made during the save. Reload before saving them." else null,
                            loaded = updated,
                            loadedRevision = updated.revision,
                            catalogues = emptyMap(),
                            draft = editedDraft,
                            conflict = editedDraft != null,
                            frozen = null,
                            // The saved provider's fingerprint may have
                            // changed (a typed key is consumed), which
                            // discards the catalogue bound to the old draft.
                            discovery = ui.discovery?.takeIf { it.stillValidFor((editedDraft ?: updated.toDraft()).providers) },
                            check = ui.check?.takeIf {
                                it.stillValidFor((editedDraft ?: updated.toDraft()).providers, updated.revision)
                            },
                        ),
                    )
                }
            } catch (error: ApiException) {
                if (!saveLlmOwner(session, cache, expected, request)) return@launch
                // A 401 invalidates the token: never replay or publish the save.
                if (error.isUnauthorized) {
                    publishLlm(expected, session, cache, { it.saveRequest == request }) {
                        it.copy(llmSettingsUi = it.llmSettingsUi.copy(saving = false, frozen = null, error = failureText("Could not save AI settings", error)))
                    }
                    expireSessionIfCurrent(session)
                    return@launch
                }
                // A 409 preserves the draft and its key material and requires
                // an explicit reload; the save is never retried automatically.
                if (error.isConflict) {
                    publishLlm(expected, session, cache, { it.saveRequest == request }) {
                        it.copy(llmSettingsUi = it.llmSettingsUi.copy(
                            saving = false,
                            conflict = true,
                            frozen = null,
                            error = null,
                        ))
                    }
                    return@launch
                }
                val deterministic = error.status in 400..499
                publishLlm(expected, session, cache, { it.saveRequest == request }) {
                    it.copy(llmSettingsUi = it.llmSettingsUi.copy(
                        saving = false,
                        frozen = if (deterministic) null else it.llmSettingsUi.frozen,
                        error = failureText("Could not save AI settings", error),
                    ))
                }
            } catch (error: IllegalArgumentException) {
                // Deterministic client-side validation: never freeze or retry.
                if (!saveLlmOwner(session, cache, expected, request)) return@launch
                publishLlm(expected, session, cache, { it.saveRequest == request }) {
                    it.copy(llmSettingsUi = it.llmSettingsUi.copy(
                        saving = false,
                        frozen = null,
                        error = "Could not save AI settings: ${error.message ?: "invalid settings"}",
                    ))
                }
            } catch (error: kotlinx.coroutines.CancellationException) {
                throw error
            } catch (error: Exception) {
                if (saveLlmOwner(session, cache, expected, request)) {
                    publishLlm(expected, session, cache, { it.saveRequest == request }) {
                        it.copy(llmSettingsUi = it.llmSettingsUi.copy(
                            saving = false,
                            frozen = it.llmSettingsUi.frozen,
                            error = failureText("Could not save AI settings", error),
                        ))
                    }
                }
            }
        }
    }

    /**
     * Imports the starred articles of a Google Reader JSON export. [document]
     * is the picked file's raw bytes; the view model keeps them so the report's
     * retry can repeat the import without the file being picked again. The
     * result is published only while the captured account still owns the UI.
     */
    fun importKept(document: ByteArray, subscribeMissing: Boolean) {
        val (cache, session) = activeAccount("the import did not run") ?: return
        if (document.size > MAX_KEPT_IMPORT_BYTES) {
            keptImportDocument = null
            _state.update { current ->
                current.copy(keptImport = KeptImportUi(error = "The export is larger than 64 MiB."))
            }
            return
        }
        keptImportDocument = document
        _state.update { current ->
            current.copy(keptImport = current.keptImport.copy(busy = true, error = null, report = null))
        }
        viewModelScope.launch(readerDispatcher) {
            try {
                val report = apiFactory(session).importKept(document, subscribeMissing)
                // Keep the bytes only while the report offers a retry; an
                // export can be 64 MiB.
                if (summarizeKeptImport(report).skipped.isEmpty()) keptImportDocument = null
                if (!currentOrExpired(session, cache)) return@launch
                _state.update { current ->
                    current.copy(keptImport = current.keptImport.copy(busy = false, report = report))
                }
            } catch (error: ApiException) {
                // A failed import shows an error, not a retry, so its file goes.
                keptImportDocument = null
                if (!currentOrExpired(session, cache)) return@launch
                _state.update { current ->
                    current.copy(keptImport = current.keptImport.copy(busy = false, error = failureText("Could not import that file", error)))
                }
                if (error.isUnauthorized) expireSessionIfCurrent(session)
            } catch (error: kotlinx.coroutines.CancellationException) {
                throw error
            } catch (error: Exception) {
                keptImportDocument = null
                if (currentOrExpired(session, cache)) {
                    _state.update { current ->
                        current.copy(keptImport = current.keptImport.copy(busy = false, error = failureText("Could not import that file", error)))
                    }
                }
            }
        }
    }

    /** Repeats the last import with `missing_feeds=subscribe`. */
    fun importKeptAgain() {
        val document = keptImportDocument ?: return
        importKept(document, subscribeMissing = true)
    }

    /** Surfaces a picked export the client could not read; no import ran. */
    fun keptImportReadFailed(message: String) {
        keptImportDocument = null
        _state.update { current ->
            current.copy(keptImport = KeptImportUi(error = message))
        }
    }

    /**
     * Imports an OPML subscription export. Every outline reports its own
     * outcome in the summary; a refresh picks the results up afterwards.
     */
    fun importOpml(document: ByteArray) {
        val (cache, session) = activeAccount("the import did not run") ?: return
        if (document.size > MAX_OPML_IMPORT_BYTES) {
            _state.update { current -> current.copy(opml = OpmlUi(error = "The OPML file is larger than 8 MiB.")) }
            return
        }
        _state.update { current -> current.copy(opml = OpmlUi(busy = true)) }
        viewModelScope.launch(readerDispatcher) {
            try {
                val results = apiFactory(session).importOpml(document)
                if (!currentOrExpired(session, cache)) return@launch
                _state.update { current -> current.copy(opml = OpmlUi(summary = summarizeOpml(results))) }
                refresh()
            } catch (error: ApiException) {
                if (currentOrExpired(session, cache)) {
                    _state.update { current -> current.copy(opml = OpmlUi(error = failureText("Could not import that file", error))) }
                }
                if (error.isUnauthorized) expireSessionIfCurrent(session)
            } catch (error: kotlinx.coroutines.CancellationException) {
                throw error
            } catch (error: Exception) {
                if (currentOrExpired(session, cache)) {
                    _state.update { current -> current.copy(opml = OpmlUi(error = failureText("Could not import that file", error))) }
                }
            }
        }
    }

    /** Surfaces a picked OPML file the client could not read or write; no import ran. */
    fun opmlFileFailed(message: String) {
        _state.update { current -> current.copy(opml = OpmlUi(error = message)) }
    }

    /** Dismisses the import report and any stale error with it. */
    fun dismissOpmlReport() {
        _state.update { current -> current.copy(opml = OpmlUi()) }
    }

    /** The account's subscriptions as OPML, or null when the export failed. */
    suspend fun exportOpml(): String? = withContext(Dispatchers.IO) {
        val (cache, session) = activeAccount("the export did not run") ?: return@withContext null
        try {
            val xml = apiFactory(session).exportOpml()
            if (currentOrExpired(session, cache)) {
                // A stale failure must not outlive the export that succeeds.
                _state.update { current -> current.copy(opml = current.opml.copy(error = null)) }
            }
            xml
        } catch (error: ApiException) {
            if (currentOrExpired(session, cache)) {
                _state.update { current -> current.copy(opml = current.opml.copy(error = failureText("Could not export subscriptions", error))) }
            }
            if (error.isUnauthorized) expireSessionIfCurrent(session)
            null
        } catch (error: kotlinx.coroutines.CancellationException) {
            throw error
        } catch (error: Exception) {
            if (currentOrExpired(session, cache)) {
                _state.update { current -> current.copy(opml = current.opml.copy(error = failureText("Could not export subscriptions", error))) }
            }
            null
        }
    }

    /**
     * Fetches exact unread counts only in unread-count mode. A failure keeps
     * the last synced counts (never zero) and reports that they are stale.
     */
    private suspend fun refreshUnreadCounts(cache: SessionCache, session: AuthenticatedSession) {
        val intent = _state.value
        if (intent.readerSettings.readingMode != ReadingMode.UNREAD_COUNTS) return
        val expected = intent.readerSettingsUi.epoch
        val generation = intent.snapshot.cursor.generation
        if (generation.isEmpty()) return
        val request = readerCountsId.incrementAndGet()
        publishReader(expected, session, cache, generation) {
            it.copy(readerSettingsUi = it.readerSettingsUi.copy(countsRequest = request))
        }
        // Pure: also called after acquiring the durable cache lock.
        fun ownsIntent(): Boolean = readerEpoch.get() == expected && isCurrent(session, cache) && _state.value.let {
            it.readerSettingsUi.epoch == expected && it.readerSettingsUi.countsRequest == request &&
                it.snapshot.cursor.generation == generation && it.readerSettings.readingMode == ReadingMode.UNREAD_COUNTS
        }
        if (!ownsIntent()) return
        val pending = cache.beginUnreadCountsRequest(generation, ::ownsIntent) ?: return
        fun owns(): Boolean = ownsIntent() && cache.ownsUnreadCounts(pending)
        try {
            val counts = apiFactory(session).unreadCounts()
            if (!cache.mergeUnreadCounts(pending, counts, ::owns) || !owns()) return
            val syncedAt = cache.cachedUnreadCountsAt(generation)
            publishReader(expected, session, cache, generation, { it.countsRequest == request && cache.ownsUnreadCounts(pending) }) {
                if (it.readerSettings.readingMode != ReadingMode.UNREAD_COUNTS) it else
                    it.copy(unreadCounts = counts, unreadCountsSyncedAt = syncedAt, unreadCountsError = null)
            }
        } catch (error: kotlinx.coroutines.CancellationException) {
            throw error
        } catch (error: Exception) {
            if (!owns()) return
            if (error is ApiException && error.isUnauthorized) {
                expireSessionIfCurrent(session)
                return
            }
            publishReader(expected, session, cache, generation, { it.countsRequest == request && cache.ownsUnreadCounts(pending) }) {
                it.copy(unreadCountsError = failureText("Could not refresh unread counts", error))
            }
        }
    }

    /**
     * Opens the front page for [period]. The cached page is published first so
     * an offline or slow launch still shows the last successful paper; the
     * fetch then refreshes it. Returning to an already loaded period does
     * nothing, which keeps the visit's order and scroll stable.
     */
    fun openFrontPage(period: FrontPagePeriod) {
        loadFrontPage(period, explicit = false, fromCache = true)
    }

    /** Applies the newest revision the background fetch found. */
    fun refreshFrontPage() {
        if (retryFailedRestore()) return
        val pending = _state.value.frontPage.pendingPage
        if (pending != null) {
            val expected = frontPageEpoch.get()
            val (cache, session) = activeAccount("the front page did not refresh") ?: return
            val request = frontPageRequest.get()
            publishFrontPage(expected, session, cache, request) {
                // Identical coverage revisions can belong to different accounts.
                if (it.frontPage.period != pending.period || it.frontPage.pendingPage !== pending) it
                else it.copy(frontPage = it.frontPage.copy(
                    page = pending,
                    updatedAt = System.currentTimeMillis(),
                    loading = false,
                    error = null,
                    pendingRevision = null,
                    pendingPage = null,
                    request = request,
                ))
            }
            return
        }
        loadFrontPage(_state.value.frontPage.period, explicit = true, fromCache = false)
    }

    /**
     * Fetches the current window without disturbing the visit. A successful
     * response with a new revision is cached and offered as
     * [FrontPageUi.pendingRevision]; the displayed page stays put until the
     * reader asks for it.
     */
    private fun backgroundFrontPage() {
        val current = _state.value.frontPage
        if (current.loading) return
        val period = current.period
        val expected = frontPageEpoch.get()
        val (cache, session) = activeAccount("the front page did not refresh") ?: return
        val request = frontPageRequest.incrementAndGet()
        viewModelScope.launch(Dispatchers.IO) {
            if (current.page == null) {
                val cached = cache.cachedFrontPage(period)
                if (cached != null && frontPageOwner(session, cache, expected, request)) {
                    publishFrontPage(expected, session, cache, request) {
                        if (it.frontPage.page == null) it.copy(frontPage = it.frontPage.copy(
                            page = cached,
                            updatedAt = cache.cachedFrontPageAt(period),
                            request = request,
                        )) else it
                    }
                }
            }
            try {
                val page = apiFactory(session).frontPage(period)
                if (!frontPageOwner(session, cache, expected, request)) return@launch
                cache.cacheFrontPage(period, page)
                publishFrontPage(expected, session, cache, request) {
                    if (it.frontPage.period != period) it
                    else {
                        val previous = it.frontPage.page
                        // An empty page has no order to protect: on first run it loads before
                        // the first fetches land, and newer coverage must not wait for Refresh.
                        val changed = previous != null && previous.revision != page.revision &&
                            previous.sections.any { section -> section.stories.isNotEmpty() }
                        it.copy(frontPage = it.frontPage.copy(
                            page = if (previous == null || !changed) page else previous,
                            updatedAt = if (previous == null || !changed) System.currentTimeMillis() else it.frontPage.updatedAt,
                            pendingRevision = if (changed) page.revision else null,
                            pendingPage = if (changed) page else null,
                            error = null,
                            request = request,
                        ))
                    }
                }
            } catch (error: ApiException) {
                if (!frontPageOwner(session, cache, expected, request)) return@launch
                if (error.isUnauthorized) {
                    expireSessionIfCurrent(session)
                    return@launch
                }
                publishFrontPage(expected, session, cache, request) { it.frontPageFailure(period, error) }
            } catch (error: kotlinx.coroutines.CancellationException) {
                throw error
            } catch (error: Exception) {
                if (frontPageOwner(session, cache, expected, request)) {
                    publishFrontPage(expected, session, cache, request) { it.frontPageFailure(period, error) }
                }
            }
        }
    }

    /** Loads [period], optionally seeding the cache first. Explicit loads replace the visit's page. */
    private fun loadFrontPage(period: FrontPagePeriod, explicit: Boolean, fromCache: Boolean) {
        val current = _state.value.frontPage
        if (current.loading && current.period == period) return
        if (!explicit && current.period == period && current.page != null) return
        val expected = frontPageEpoch.get()
        val (cache, session) = activeAccount("the front page did not load") ?: return
        val request = frontPageRequest.incrementAndGet()
        publishFrontPage(expected, session, cache, request) {
            it.copy(frontPage = it.frontPage.copy(
                period = period,
                page = if (it.frontPage.period == period) it.frontPage.page else null,
                loading = true,
                error = null,
                pendingRevision = null,
                pendingPage = null,
                request = request,
            ))
        }
        viewModelScope.launch(Dispatchers.IO) {
            if (fromCache) {
                val cached = cache.cachedFrontPage(period)
                if (cached != null && frontPageOwner(session, cache, expected, request)) {
                    publishFrontPage(expected, session, cache, request) {
                        if (it.frontPage.page == null) it.copy(frontPage = it.frontPage.copy(
                            page = cached,
                            updatedAt = cache.cachedFrontPageAt(period),
                        )) else it
                    }
                }
            }
            try {
                val page = apiFactory(session).frontPage(period)
                if (!frontPageOwner(session, cache, expected, request)) return@launch
                cache.cacheFrontPage(period, page)
                publishFrontPage(expected, session, cache, request) {
                    if (it.frontPage.period != period) it
                    else it.copy(frontPage = it.frontPage.copy(
                        page = page,
                        updatedAt = System.currentTimeMillis(),
                        loading = false,
                        error = null,
                        pendingRevision = null,
                        pendingPage = null,
                        request = request,
                    ))
                }
            } catch (error: ApiException) {
                if (!frontPageOwner(session, cache, expected, request)) return@launch
                if (error.isUnauthorized) {
                    expireSessionIfCurrent(session)
                    return@launch
                }
                publishFrontPage(expected, session, cache, request) { it.frontPageFailure(period, error) }
            } catch (error: kotlinx.coroutines.CancellationException) {
                throw error
            } catch (error: Exception) {
                if (frontPageOwner(session, cache, expected, request)) {
                    publishFrontPage(expected, session, cache, request) { it.frontPageFailure(period, error) }
                }
            }
        }
    }

    private fun frontPageOwner(session: AuthenticatedSession, cache: SessionCache, expected: Long, request: Long): Boolean =
        frontPageEpoch.get() == expected && isCurrent(session, cache) && frontPageRequest.get() == request

    /** Applies [transform] only while the captured account and request still own the state. */
    private fun publishFrontPage(
        expected: Long,
        session: AuthenticatedSession,
        cache: SessionCache,
        request: Long,
        transform: (UiState) -> UiState,
    ) {
        _state.update { current ->
            if (frontPageEpoch.get() == expected && frontPageRequest.get() == request && isCurrent(session, cache)) {
                transform(current)
            } else {
                current
            }
        }
    }

    /** A failed load keeps any displayed page and reports the stale/offline time. */
    private fun UiState.frontPageFailure(period: FrontPagePeriod, error: Exception): UiState {
        if (frontPage.period != period) return this
        val message = failureText("Could not refresh the front page", error)
        return copy(frontPage = frontPage.copy(
            loading = false,
            error = if (frontPage.page == null) message else "Offline. Showing the last updated page.",
        ))
    }

    /** Seeds the visible page from disk while preserving any active request. */
    private fun FrontPageUi.withCachedPage(cache: SessionCache): FrontPageUi {
        if (page != null) return this
        val cached = cache.cachedFrontPage(period) ?: return this
        return copy(page = cached, updatedAt = cache.cachedFrontPageAt(period))
    }

    /**
     * Marks the entry read because you opened it, in the reader or in Read
     * in feed. Opening is the only automatic read mark: scrolling a list and
     * reloading an open article after a rotation never call this.
     */
    internal fun markSeen(entryId: Long, onSaved: (ReversibleAction) -> Unit = {}) {
        queue(entryId, "seen", SyncEngine.KIND_PASSIVE, onSaved = onSaved) { state ->
            listOf(RegisterIntent(SyncEngine.REGISTER_SEEN, JsonPrimitive(SyncEngine.VALUE_SEEN), state.seen.value))
        }
    }

    internal fun later(entryId: Long, onSaved: (ReversibleAction) -> Unit = {}) {
        act(entryId, EntryActionName.LATER, SyncEngine.REGISTER_SHELF, JsonPrimitive(SyncEngine.VALUE_LATER), onSaved)
    }

    /** Takes the entry out of Later without moving it to Done. */
    internal fun unlater(entryId: Long, onSaved: (ReversibleAction) -> Unit = {}) {
        act(entryId, EntryActionName.UNLATER, SyncEngine.REGISTER_SHELF, JsonPrimitive(SyncEngine.VALUE_NONE), onSaved)
    }

    internal fun done(entryId: Long, onSaved: (ReversibleAction) -> Unit = {}) {
        act(entryId, EntryActionName.DONE, SyncEngine.REGISTER_SHELF, JsonPrimitive(SyncEngine.VALUE_DONE), onSaved)
    }

    internal fun keep(entryId: Long, onSaved: (ReversibleAction) -> Unit = {}) {
        act(entryId, EntryActionName.KEEP, SyncEngine.REGISTER_KEPT, JsonPrimitive(true), onSaved)
    }

    internal fun unkeep(entryId: Long, onSaved: (ReversibleAction) -> Unit = {}) {
        act(entryId, EntryActionName.UNKEEP, SyncEngine.REGISTER_KEPT, JsonPrimitive(false), onSaved)
    }

    /**
     * Marks a read article unread again. A Done shelf is cleared with it (the
     * server rule the engine enforces), and [undo] restores both registers.
     * Short of [undo], only opening the article reads it again.
     */
    internal fun markUnread(entryId: Long, onSaved: (ReversibleAction) -> Unit = {}) {
        queue(
            entryId, EntryActionName.UNREAD.id, SyncEngine.KIND_EXPLICIT, EntryActionName.UNREAD, onSaved,
            build = ::unreadIntents,
        )
    }

    /** Writes back the registers [action] wrote and nothing has changed since. */
    internal fun undo(
        action: ReversibleAction,
        onNotSaved: () -> Unit = {},
        onSaved: (ReversibleAction) -> Unit = {},
    ) {
        queue(
            action.entryId, "undo", SyncEngine.KIND_EXPLICIT,
            onSaved = onSaved,
            onNotSaved = onNotSaved,
        ) { state -> undoIntents(action, state) }
    }

    private fun act(entryId: Long, name: EntryActionName, register: String, value: JsonElement, onSaved: (ReversibleAction) -> Unit) {
        queue(entryId, name.id, SyncEngine.KIND_EXPLICIT, name, onSaved) { state ->
            listOf(RegisterIntent(register, value, valueOf(state, register)))
        }
    }

    /**
     * Queues the register writes [build] derives from the entry's current
     * state, as one action. [undoable] names the action for its undo snackbar.
     * [onSaved] reports success only after the writes are durably queued,
     * carrying the values undo must restore; [onNotSaved] reports an action
     * that never reached the durable queue.
     *
     * The account is captured on the calling thread, so an action never lands
     * on the account signed in after a switch. Whether the store still holds
     * its session is checked in the coroutine: reading the store decrypts the
     * token, too slow for every action on the main thread. Actions run on the
     * single-thread [actionDispatcher] in call order: a passive write queued
     * before an explicit one must not execute after it, where the engine's
     * per-register coalescing would replace the explicit write with the
     * passive one.
     */
    private fun queue(
        entryId: Long,
        opId: String,
        kind: String,
        undoable: EntryActionName? = null,
        onSaved: (ReversibleAction) -> Unit = {},
        onNotSaved: () -> Unit = {},
        build: (ch.lkmc.earnest.core.State) -> List<RegisterIntent>,
    ) {
        val handles = account?.let { cache -> activeSession?.let { session -> cache to session } }
        // Without them the account is still restoring; activeAccount says so.
        val active = handles ?: activeAccount("the action was not saved")
        if (active == null) {
            onNotSaved()
            return
        }
        val (cache, session) = active
        viewModelScope.launch(actionDispatcher) {
            var saved = false
            try {
                cache.withEngine { syncEngine ->
                    if (!currentOrExpired(session, cache)) return@withEngine
                    val principal = cache.identity.principalId
                    if (principal == 0L || syncEngine.snapshot().cursor.generation.isEmpty()) {
                        _state.update { current -> current.copy(error = "Still signing in; the action was not saved.") }
                        return@withEngine
                    }
                    val current = syncEngine.state(principal, entryId)
                    val intents = build(current)
                    intents.forEachIndexed { index, intent ->
                        val write = StateWrite(
                            opId = "$opId-$entryId-${java.util.UUID.randomUUID()}-$index",
                            principal = principal,
                            entryId = entryId,
                            register = intent.register,
                            value = intent.value,
                            base = Revision(syncEngine.snapshot().cursor.generation, revOf(current, intent.register)),
                            occurredAt = Instant.now().toString(),
                            kind = kind,
                        )
                        syncEngine.queue(write)
                    }
                    syncEngine.flush()
                    saved = true
                    onSaved(ReversibleAction(
                        entryId = entryId,
                        message = undoable?.message.orEmpty(),
                        prior = intents.associate { it.register to it.prior },
                        written = intents.associate { it.register to it.value },
                    ))
                    val restored = restoredState(syncEngine, principal)
                    search.invalidateForGeneration(restored.snapshot.cursor.generation)
                    val agentChanges = cache.agentChanges()
                    _state.update { current -> current.copy(
                        snapshot = restored.snapshot,
                        states = restored.states,
                        cadences = restored.cadences,
                        agentChanges = agentChanges,
                        sessionAgentChanges = activitySince(agentChanges, sessionStartedAt),
                    ) }
                    flushScheduler.request()
                }
            } catch (error: kotlinx.coroutines.CancellationException) {
                throw error
            } catch (error: Exception) {
                if (currentOrExpired(session, cache)) {
                    // A failure after the flush is a refresh problem, not a
                    // save problem: the writes are already durable.
                    val what = if (saved) "The action was saved, but the view could not refresh" else "Could not save the action"
                    _state.update { current -> current.copy(error = failureText(what, error)) }
                }
            } finally {
                if (!saved) onNotSaved()
            }
        }
    }

    /**
     * Sends the durable outbox shortly after the last queued action. A network
     * failure leaves the queue intact for the periodic sync; only a rejected
     * operation is reported, because local state still shows the intent.
     */
    private suspend fun flushOutbox() {
        // Room refuses main-thread access, so the flush leaves Main after the debounce.
        withContext(Dispatchers.IO) {
            val cache = account ?: return@withContext
            val session = activeSession ?: return@withContext
            if (!currentOrExpired(session, cache)) return@withContext
            try {
                // withSync serialises the flush against pull cycles; its engine
                // sections take SyncAccess.mutex only around load-mutate-save,
                // so the batch request never blocks a queued action.
                val synced = cache.withSync(apiFactory(session)) { repository ->
                    if (!currentOrExpired(session, cache)) return@withSync null
                    val rejected = repository.flush()
                    val expired = repository.expire(Instant.now()).map { it.operation.opId }
                    rejected to expired
                } ?: return@withContext
                val (rejected, expired) = synced
                cache.withEngine { syncEngine ->
                    if (!currentOrExpired(session, cache)) return@withEngine
                    // The session's river membership is left alone: only a refresh
                    // starts a new one, so passive seen marks do not drop rows.
                    // The update is atomic: a concurrent writer (refresh's loading
                    // flag, an action error) must not be clobbered by this rebuild.
                    // Read the engine before the update: its lambda may run more than once.
                    val snapshot = syncEngine.snapshot()
                    search.invalidateForGeneration(snapshot.cursor.generation)
                    val principalId = cache.identity.principalId
                    val states = effectiveStates(syncEngine, principalId)
                    val agentChanges = cache.agentChanges()
                    _state.update { current ->
                        current.copy(
                            snapshot = snapshot,
                            principalId = principalId,
                            states = states,
                            agentChanges = agentChanges,
                            sessionAgentChanges = activitySince(agentChanges, sessionStartedAt),
                            rejected = rejected,
                            error = droppedOperationMessage(rejected, expired) ?: current.error,
                        )
                    }
                }
            } catch (error: ApiException) {
                if (!currentOrExpired(session, cache)) return@withContext
                if (error.isUnauthorized && sessions.current() == session) {
                    // Clear only the session that failed: a login that completed
                    // concurrently must not lose its token or get signed out.
                    expireSessionIfCurrent(session)
                }
            } catch (error: kotlinx.coroutines.CancellationException) {
                throw error
            } catch (error: Exception) {
                // The queue is durable; the periodic sync retries without user action.
            }
        }
    }

    fun subscribe(url: String, cadence: String) {
        viewModelScope.launch(Dispatchers.IO) {
            val api = api() ?: return@launch
            runCatching { api.subscribe(SubscriptionBody(url = url, opId = opId("subscribe"), cadence = cadence)) }
                .onSuccess { refresh() }
                .onFailure { _state.update { current -> current.copy(error = failureText("Could not subscribe", it)) } }
        }
    }

    fun unsubscribe(subscriptionId: Long) {
        viewModelScope.launch(Dispatchers.IO) {
            val api = api() ?: return@launch
            runCatching { api.unsubscribe(subscriptionId, opId("unsubscribe")) }
                .onSuccess { refresh() }
                .onFailure { _state.update { current -> current.copy(error = failureText("Could not unsubscribe", it)) } }
        }
    }

    fun setCadence(subscriptionId: Long, cadence: String, onSaved: () -> Unit = {}) {
        viewModelScope.launch(Dispatchers.IO) {
            val api = api() ?: return@launch
            runCatching {
                api.updateSubscription(subscriptionId, SubscriptionPatch(opId = opId("cadence"), cadence = cadence))
            }.onSuccess {
                savedCadence[subscriptionId] = cadence
                onSaved()
                refresh()
            }
            .onFailure { _state.update { current -> current.copy(error = failureText("Could not save the cadence", it)) } }
        }
    }

    /**
     * Restores the cadence [written] replaced, leaving one alone that a later
     * change of this client's replaced it with. The refreshed snapshot is a
     * second signal: it lags the write, so showing what the change replaced
     * must not block the restore, but a third value there means another
     * writer changed the feed and undo leaves it alone. Returns whether the
     * restore started.
     */
    fun undoCadence(subscriptionId: Long, restore: String, written: String): Boolean {
        if (savedCadence[subscriptionId] != written) return false
        val shown = _state.value.snapshot.objects
            .firstOrNull { it.kind == SyncEngine.OBJECT_SUBSCRIPTION && it.id == subscriptionId }
            ?.let(ch.lkmc.earnest.core.River::cadence)
        if (shown != null && shown != written && shown != restore) return false
        setCadence(subscriptionId, restore)
        return true
    }

    fun revert(activityId: Long) {
        viewModelScope.launch(Dispatchers.IO) {
            val api = api() ?: return@launch
            runCatching { api.revertActivity(activityId, opId("revert")) }
                .onSuccess { refresh() }
                .onFailure { _state.update { current -> current.copy(error = failureText("Could not revert the change", it)) } }
        }
    }

    /**
     * Fetches the signed content URL and caches the readable content. Returns
     * null when the server cannot be reached and nothing is cached, and signs
     * the account out on a 401 instead of serving cached articles under a
     * revoked token.
     *
     * The signed URL is requested first so display never waits for the raw
     * content round trip; the content still warms the offline copy
     * asynchronously. When no URL is issued, the content is fetched inline and
     * serves as the fallback, as before.
     *
     * [agentSelected] marks an entry an agent surfaced (a notification, a deep
     * link or an agent-change notice). Its images wait for a click so that
     * automatic image loading cannot tell a publisher which entry an agent
     * chose (docs/research/llm.md, "Agent selection stays unobservable").
     */
    suspend fun openEntry(entryId: Long, agentSelected: Boolean = false): ContentUrlResult? = withContext(Dispatchers.IO) {
        val (cache, session) = activeAccount("the entry was not loaded") ?: return@withContext null
        val api = apiFactory(session)
        val cached = cache.db.content().get(entryId)
        val url = try {
            api.contentUrl(entryId, mode = if (agentSelected) "click" else null)
        } catch (error: ApiException) {
            if (error.isUnauthorized) {
                if (currentOrExpired(session, cache)) expireSessionIfCurrent(session)
                return@withContext null
            }
            null
        } catch (error: kotlinx.coroutines.CancellationException) {
            throw error
        } catch (error: Exception) {
            null
        }
        if (!currentOrExpired(session, cache)) return@withContext null
        if (url != null) {
            warmContentCache(cache, session, api, entryId)
            return@withContext ContentUrlResult(url.url, url.expiresAt, cached?.html)
        }
        val content = try {
            api.content(entryId)
        } catch (error: ApiException) {
            if (error.isUnauthorized) {
                if (currentOrExpired(session, cache)) expireSessionIfCurrent(session)
                return@withContext null
            }
            null
        } catch (error: kotlinx.coroutines.CancellationException) {
            throw error
        } catch (error: Exception) {
            null
        }
        if (content != null && isCurrent(session, cache)) saveContent(cache, entryId, content)
        if (!currentOrExpired(session, cache)) return@withContext null
        val fallback = content?.html ?: cached?.html
        if (fallback != null) ContentUrlResult(null, null, fallback) else null
    }

    /** Warms the offline copy without gating display on the round trip. */
    private fun warmContentCache(cache: SessionCache, session: AuthenticatedSession, api: EarnestApi, entryId: Long) {
        viewModelScope.launch(Dispatchers.IO) {
            val content = try {
                api.content(entryId)
            } catch (error: ApiException) {
                if (error.isUnauthorized && currentOrExpired(session, cache)) expireSessionIfCurrent(session)
                null
            } catch (error: kotlinx.coroutines.CancellationException) {
                throw error
            } catch (error: Exception) {
                null
            } ?: return@launch
            if (isCurrent(session, cache)) saveContent(cache, entryId, content)
        }
    }

    private suspend fun saveContent(cache: SessionCache, entryId: Long, content: Content) {
        cache.db.content().save(
            ContentEntity(
                entryId = entryId,
                html = content.html,
                text = content.text,
                sanitizerVersion = content.sanitizerVersion,
                source = content.source,
                updatedAt = System.currentTimeMillis(),
            ),
        )
    }

    fun activity(since: String) = kotlinx.coroutines.flow.flow {
        val api = api() ?: return@flow
        emit(runCatching { api.activity(since = since, limit = 100, grouped = true) }.getOrNull())
    }

    /** Resolves a stored notification to the entry it should open. */
    suspend fun notificationEntry(notificationId: Long): Long? = withContext(Dispatchers.IO) {
        val (cache, session) = activeAccount("the entry was not loaded") ?: return@withContext null
        val entry = runCatching { apiFactory(session).notification(notificationId).entryIds?.firstOrNull() }.getOrNull()
        entry.takeIf { currentOrExpired(session, cache) }
    }

    internal suspend fun loadEntry(entryId: Long): ch.lkmc.earnest.core.CachedEntry? = withContext(Dispatchers.IO) {
        val (cache, session) = activeAccount("the entry was not loaded") ?: return@withContext null
        val entry = cache.repository(apiFactory(session)).loadEntry(entryId)
        cache.withEngine { engine ->
            if (!currentOrExpired(session, cache)) return@withEngine null
            val snapshot = engine.snapshot()
            search.invalidateForGeneration(snapshot.cursor.generation)
            val states = effectiveStates(engine, cache.identity.principalId)
            _state.update { current -> current.copy(snapshot = snapshot, states = states) }
            entry
        }
    }

    private fun isCurrent(session: AuthenticatedSession, cache: SessionCache): Boolean =
        account === cache && activeSession == session && sessions.current() == session

    /**
     * [isCurrent] plus the side effect a dropped session needs: when the store
     * lost the token (a background sync hit 401), the UI signs out instead of
     * dropping the action silently.
     */
    private fun currentOrExpired(session: AuthenticatedSession, cache: SessionCache): Boolean {
        if (isCurrent(session, cache)) return true
        if (sessions.current() == null) sessionExpired()
        return false
    }

    /**
     * The live account for a foreground action, or null when it cannot run. A
     * dropped token signs the UI out; missing handles mean the account cache
     * is still restoring, or failed to, and report [outcome] (such as "the
     * refresh did not run") instead of a silent drop. A newer session in the
     * store leaves its own owner to report.
     */
    private fun activeAccount(outcome: String): Pair<SessionCache, AuthenticatedSession>? {
        val cache = account
        val session = activeSession
        if (cache != null && session != null && isCurrent(session, cache)) return cache to session
        if (sessions.current() == null) sessionExpired()
        else if (cache == null || session == null) _state.update { it.copy(error = accountUnavailableText(outcome)) }
        return null
    }

    /** Why an action found no account handles: a restore still running, or one that failed. */
    private fun accountUnavailableText(outcome: String): String {
        val failed = failedRestore.get()
        return if (failed != null && failed == sessions.current()) {
            "The account cache did not load; $outcome. $RESTORE_RETRY_HINT"
        } else {
            "Still signing in; $outcome."
        }
    }

    /**
     * Restarts a failed account restore for the stored session, which
     * refreshes once it succeeds. A refresh you ask for retries at once; the
     * periodic foreground refresh retries a lasting failure every few
     * minutes. Returns false when no restore failed, so the caller runs as
     * usual. Only one caller claims each failure.
     */
    private fun retryFailedRestore(): Boolean {
        val failed = failedRestore.get() ?: return false
        if (account != null || sessions.current() != failed || !failedRestore.compareAndSet(failed, null)) return false
        onLoggedIn()
        return true
    }

    /**
     * The verified reader scope still owns this account. The epoch is checked
     * both on the counter and inside the published state: a replacement state
     * stamped with a newer epoch can never satisfy an older intent, so the
     * check cannot ABA back into a dead scope. [currentOrExpired] adds the
     * sign-out side effect a dropped session needs.
     */
    private fun readerCurrent(session: AuthenticatedSession, cache: SessionCache, expected: Long): Boolean =
        readerEpoch.get() == expected && _state.value.readerSettingsUi.epoch == expected &&
            currentOrExpired(session, cache)

    /** [readerCurrent] plus ownership of the in-flight load request. */
    private fun loadOwner(session: AuthenticatedSession, cache: SessionCache, expected: Long, request: Long): Boolean =
        readerCurrent(session, cache, expected) && _state.value.readerSettingsUi.loadRequest == request

    /** [readerCurrent] plus ownership of the in-flight save request. */
    private fun saveOwner(session: AuthenticatedSession, cache: SessionCache, expected: Long, request: Long): Boolean =
        readerCurrent(session, cache, expected) && _state.value.readerSettingsUi.saveRequest == request

    /**
     * Applies [transform] only while the captured epoch, account and snapshot
     * generation still own the state and [owns] accepts the current request
     * identity. The checks run inside the CAS update, so a reset or restore
     * can never lend the publication a new scope.
     */
    private fun publishReader(
        expected: Long,
        session: AuthenticatedSession,
        cache: SessionCache,
        generation: String,
        owns: (ReaderSettingsUi) -> Boolean = { true },
        transform: (UiState) -> UiState,
    ) {
        _state.update { current ->
            val ui = current.readerSettingsUi
            if (readerEpoch.get() == expected && ui.epoch == expected && owns(ui) &&
                isCurrent(session, cache) && current.snapshot.cursor.generation == generation
            ) transform(current) else current
        }
    }

    /**
     * The verified LLM scope still owns this account. The epoch is checked on
     * the counter and inside the published state, so a replacement state
     * stamped with a newer epoch can never satisfy an older intent. LLM
     * settings are not part of the snapshot, so no generation fence applies.
     */
    private fun llmCurrent(session: AuthenticatedSession, cache: SessionCache, expected: Long): Boolean =
        llmEpoch.get() == expected && _state.value.llmSettingsUi.epoch == expected && currentOrExpired(session, cache)

    /** [llmCurrent] plus ownership of the in-flight LLM load request. */
    private fun loadLlmOwner(session: AuthenticatedSession, cache: SessionCache, expected: Long, request: Long): Boolean =
        llmCurrent(session, cache, expected) && _state.value.llmSettingsUi.loadRequest == request

    /** [llmCurrent] plus ownership of the in-flight LLM save request. */
    private fun saveLlmOwner(session: AuthenticatedSession, cache: SessionCache, expected: Long, request: Long): Boolean =
        llmCurrent(session, cache, expected) && _state.value.llmSettingsUi.saveRequest == request

    /** [llmCurrent] plus ownership of the in-flight catalogue request. */
    private fun discoveryLlmOwner(session: AuthenticatedSession, cache: SessionCache, expected: Long, request: Long): Boolean =
        llmCurrent(session, cache, expected) && _state.value.llmSettingsUi.let { it.discovery?.request == request && it.discoveryCurrent() }

    /** [llmCurrent] plus ownership of the in-flight model check. */
    private fun checkLlmOwner(session: AuthenticatedSession, cache: SessionCache, expected: Long, request: Long): Boolean =
        llmCurrent(session, cache, expected) && _state.value.llmSettingsUi.let { it.checkRequest == request && it.checkCurrent() }

    /**
     * Applies [transform] only while the captured epoch and account still own
     * the state and [owns] accepts the current request identity. The checks
     * run inside the CAS update, so a reset can never lend the publication a
     * new scope.
     */
    private fun publishLlm(
        expected: Long,
        session: AuthenticatedSession,
        cache: SessionCache,
        owns: (LlmSettingsUi) -> Boolean = { true },
        transform: (UiState) -> UiState,
    ) {
        _state.update { current ->
            val ui = current.llmSettingsUi
            if (llmEpoch.get() == expected && ui.epoch == expected && owns(ui) && isCurrent(session, cache)) transform(current) else current
        }
    }

    /**
     * Projects cached reader settings into the UI after a cache restore. A new
     * generation drops the draft and the pending request: revisions across
     * generations are incomparable, so the restored baseline always wins. The
     * same generation publishes the newer known revision and keeps a dirty
     * draft, whose baseline only advances once the draft is gone.
     */
    private fun UiState.withProjectedReader(restored: UiState, restore: Boolean, restoreEpoch: Long): UiState =
        if (restore) {
            copy(
                readerSettings = restored.readerSettings,
                readerSettingsRev = restored.readerSettingsRev,
                readerSettingsUi = ReaderSettingsUi(
                    loaded = restored.readerSettingsUi.loaded,
                    loadedRev = restored.readerSettingsRev,
                    epoch = restoreEpoch,
                ),
            )
        } else {
            val canonical = if (restored.readerSettingsRev > readerSettingsRev) restored.readerSettings else readerSettings
            val canonicalRev = maxOf(restored.readerSettingsRev, readerSettingsRev)
            copy(
                readerSettings = canonical,
                readerSettingsRev = canonicalRev,
                readerSettingsUi = if (readerSettingsUi.draft == null) {
                    readerSettingsUi.copy(
                        loaded = canonical.takeIf { restored.readerSettingsUi.loaded != null || readerSettingsUi.loaded != null },
                        loadedRev = canonicalRev,
                    )
                } else {
                    readerSettingsUi
                },
            )
        }

    /** Credential comparison and removal are one operation across all writers. */
    private fun expireSessionIfCurrent(session: AuthenticatedSession) {
        if (sessions.clearToken(session) && sessions.current() == null) sessionExpired()
    }

    /** The stored session is gone: drop the account state and show sign-in. */
    private fun sessionExpired() {
        failedRestore.set(null)
        search.reset()
        frontPageEpoch.incrementAndGet()
        clearFrontPageCache()
        account = null
        activeSession = null
        mediaClient = null
        savedCadence.clear()
        keptImportDocument = null
        _state.value = UiState(
            readerSettingsUi = ReaderSettingsUi(epoch = readerEpoch.incrementAndGet()),
            llmSettingsUi = LlmSettingsUi(epoch = llmEpoch.incrementAndGet()),
        )
        if (_loggedIn.value) _sessionNotice.value = "Your session expired. Sign in again."
        _loggedIn.value = false
        viewModelScope.launch { widgetRefresh(getApplication()) }
    }

    private fun api(): EarnestApi? =
        activeAccount("the action was not saved")?.let { apiFactory(it.second) }

    /**
     * A stored feed icon or entry thumbnail for the live account, or null
     * when none exists or it cannot be fetched. The images are decorative, so
     * failures report nothing to the UI.
     */
    internal suspend fun mediaBitmap(path: String): ImageBitmap? {
        val cache = account ?: return null
        val session = activeSession ?: return null
        if (!isCurrent(session, cache)) return null
        val api = mediaApi(session)
        val image = mediaCache.load(session.identity.cacheKey, path) { api.media(it) }
        return image.takeIf { isCurrent(session, cache) }
    }

    private fun clearFrontPageCache() {
        account?.let { cache ->
            cache.clearFrontPages()
            mediaCache.clearAccount(cache.identity.cacheKey)
        }
    }

    /**
     * One API client for a session's images: each EarnestApi builds its own
     * HTTP client, and a list shows dozens of images, which should share
     * pooled connections rather than open one each. A list opens its loads
     * at once, so the create-and-store is checked again under the lock.
     */
    private fun mediaApi(session: AuthenticatedSession): EarnestApi {
        mediaClient?.let { (owner, api) -> if (owner === session) return api }
        return synchronized(this) {
            mediaClient?.let { (owner, api) -> if (owner === session) return api }
            apiFactory(session).also { mediaClient = session to it }
        }
    }

    /** Cache fallback must not turn cancellation or expired credentials into success. */
    private inline fun <T> optionalMetadata(fetch: () -> T): Result<T> = try {
        Result.success(fetch())
    } catch (error: Exception) {
        if (error is kotlinx.coroutines.CancellationException || (error is ApiException && error.isUnauthorized)) throw error
        Result.failure(error)
    }

    /** Maps principal IDs to the names agents chose for themselves. */
    private suspend fun principalNames(api: EarnestApi): Map<Long, String> =
        optionalMetadata { api.tokens() }.getOrDefault(emptyList())
            .filter { it.revokedAt == null && it.name.isNotBlank() }
            .associate { it.principalId to it.name }

    /** Keeps the last known agent names so briefs stay labelled offline. */
    private fun savePrincipalNames(cache: SessionCache, names: Map<Long, String>) {
        if (names.isEmpty()) return
        val encoded = runCatching {
            json.encodeToString(MapSerializer(Long.serializer(), String.serializer()), names)
        }.getOrNull() ?: return
        cache.preferences
            .edit { putString(KEY_PRINCIPALS, encoded) }
    }

    private fun cachedPrincipalNames(cache: SessionCache): Map<Long, String> {
        val encoded = cache.preferences
            .getString(KEY_PRINCIPALS, null) ?: return emptyMap()
        return runCatching {
            json.decodeFromString(MapSerializer(Long.serializer(), String.serializer()), encoded)
        }.getOrDefault(emptyMap())
    }

    private suspend fun cacheBriefs(cache: SessionCache, briefs: List<Annotation>) {
        cache.db.briefs().clear()
        cache.db.briefs().saveAll(briefs.map { BriefEntity(it.principalId, it.value, it.rev) })
    }

    private fun effectiveStates(syncEngine: SyncEngine, principal: Long): Map<Long, State> {
        if (principal == 0L) return emptyMap()
        return syncEngine.states(principal)
    }

    /**
     * The notice's error for [status]. A sync cycle in flight settles the
     * notice when it finishes, so its own stale mark keeps the [previous]
     * error instead of flashing as a failure.
     */
    private fun agentChangesNotice(status: AgentChangesStatus, previous: String?): String? = when (status) {
        AgentChangesStatus.CURRENT -> null
        AgentChangesStatus.STALE -> previous ?: AGENT_CHANGES_STALE_MESSAGE
        AgentChangesStatus.REFRESHING -> previous
    }

    private fun opId(action: String) = "$action-${java.util.UUID.randomUUID()}"

    /** Summarises dropped operations without exposing internal operation IDs. */
    private fun droppedOperationMessage(rejected: List<RejectedOperation>, expired: List<String>): String? {
        if (rejected.isEmpty() && expired.isEmpty()) return null
        val expiredCount = rejected.count { it.status == "expired" } + expired.size
        val goneCount = rejected.count { it.status == "gone" }
        val otherCount = rejected.size - rejected.count { it.status == "expired" || it.status == "gone" }
        val parts = mutableListOf<String>()
        if (expiredCount > 0) parts += "$expiredCount expired before they could sync"
        if (goneCount > 0) parts += "$goneCount could not be applied because the article was removed"
        if (otherCount > 0) parts += "$otherCount could not be synced"
        return "Some reading actions could not be synced: " + parts.joinToString(", ")
    }

    companion object {
        private const val KEY_PRINCIPALS = "principal_names"
        private const val AGENT_CHANGES_STALE_MESSAGE =
            "Agent changes could not be refreshed. Reconnect to check automated actions."
        private const val FLUSH_DEBOUNCE_MILLIS = 1500L
    }
}

/** Refreshing retries a failed account restore (see AppViewModel.retryFailedRestore). */
private const val RESTORE_RETRY_HINT = "Refresh to try again."

/** Names the failed action; a blank message still leaves a readable error. */
private fun failureText(action: String, error: Throwable): String =
    error.message?.takeIf { it.isNotBlank() }?.let { "$action: $it" } ?: "$action."

/** The signed content URL plus the cached HTML fallback for offline reading. */
data class ContentUrlResult(
    val url: String?,
    val expiresAt: String?,
    val cachedHtml: String?,
)
