// Modified for pshell in 2026 under the Apache License, Version 2.0.

package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/vivaui/viva/text"
	"pshell/internal/ai/agent"
	"pshell/internal/ai/attach"
	"pshell/internal/ai/cli"
	"pshell/internal/ai/gate"
	"pshell/internal/ai/llm"
	"pshell/internal/ai/reasoning"
	"pshell/internal/ai/risk"
	"pshell/internal/ai/store"
	"pshell/internal/ai/tools"
	"pshell/internal/desktop/ocr"
	layoutcore "pshell/internal/workspace"
)

// aiItemKind is what one row of the assistant's conversation is.
type aiItemKind uint8

const (
	aiUser aiItemKind = iota
	aiAssistant
	aiReasoning
	aiTool
	aiNotice       // something the application says, not the model
	aiTargetChange // the primary connection changed between questions
	aiLocalInfo    // local assistant controls and status
)

// aiToolStatus is where a tool call stands.
type aiToolStatus uint8

const (
	aiToolRunning aiToolStatus = iota
	aiToolWaiting              // waiting for the user's approval
	aiToolDone
	aiToolFailed
	aiToolDenied
)

// aiItem is one row: a message, a model's reasoning, a tool call with its
// outcome, or a notice.
type aiItem struct {
	targetLabel string // connection snapshot; never inferred from the current tab
	targetKey   string // comparison only; never resolves a persisted session
	kind        aiItemKind
	text        string
	call        llm.ToolCall
	status      aiToolStatus
	result      string
	screenshot  []byte // encoded desktop image, kept only with the open conversation
	risk        risk.Level
	// attachments are the files a user message was sent with, by name.
	attachments []aiAttachmentRef
	// pending says a message sent while a request ran has not reached the
	// model yet; see ai_interject.go.
	pending aiPendingKind
}

// aiApproval is a question to the user from a tool call that needs a yes.
type aiApproval struct {
	notified bool // waiting for this window to regain focus
	request  gate.Request
	reply    chan aiAnswer
	// escalation is Ask mode's request to switch to Agent. It runs nothing and
	// has no reply channel; the answer starts a new run instead.
	escalation bool
}

type aiAnswer struct {
	approved bool
	text     string
}

// aiSettings are the assistant's choices, kept in the AI database.
type aiSettings struct {
	autoUpTo     risk.Level
	maxSteps     int
	contextLines int
	maxTextBytes int
	redact       bool
	keepHistory  bool
	desktopOCR   bool
	// External access (MCP): whether it is enabled and the shared access level.
	mcpEnabled bool
	mcpMode    gate.Mode
	// agentMode is the independent access level of the stdio server.
	agentMode gate.Mode
	// defaultProvider and defaultModel are the model new questions go to.
	defaultProvider, defaultModel string
}

func defaultAISettings() aiSettings {
	return aiSettings{
		autoUpTo: risk.Low, maxSteps: 30, contextLines: 60, maxTextBytes: attach.MaxTextBytes,
		redact: true, keepHistory: true, desktopOCR: ocr.Available,
		mcpMode: gate.ModeObserve, agentMode: gate.ModeObserve,
	}
}

// aiState is everything the assistant keeps in a window. It costs nothing until
// the panel is first opened: no database, no goroutine, no request.
type aiState struct {
	aiHistoryState
	resumeHint            string
	noteMentions          []aiNoteReference
	requestNoteReferences []aiNoteReference
	skillName             string  // selected for following questions in this conversation
	requestSkill          aiSkill // snapshot for Ask escalation and its retry
	targetNamespace       string  // distinguishes stored context across window lifetimes
	target                gate.SessionInfo
	// extras are the other connections ticked in the selector. They go with every
	// question the way @references do, and are only meaningful beside a target.
	extras    []gate.SessionInfo
	targetSet bool // false only while a new conversation follows the visible terminal
	inbox     *aiInbox
	drained   []func(*State)
	backend   *aiBackend
	jobs      map[string]*aiJob // background terminal commands, by id

	open           bool                            // 非终端页（如主机列表）的面板显示状态，同时作为未显式操作过的工作区的默认回退态
	openWorkspaces map[layoutcore.WorkspaceID]bool // 各工作区标签页独立的 AI 面板显式开关状态
	mode           agent.Mode
	// autoUpTo is the highest risk this conversation runs without asking, when
	// the user picked a scope from the chip. Nil follows settings.autoUpTo. The
	// pick belongs to the conversation and is never stored: a restart or a new
	// conversation goes back to the setting.
	autoUpTo *risk.Level
	// retry says the next aiSend continues the existing history, whose last
	// message is the user question, instead of adding a second user bubble. An
	// Ask-mode escalation sets it when the user approves the switch.
	retry bool
	// answerOnly makes the retried Ask run tool-less after the user declined a
	// switch to Agent, so the model can still answer instead of stopping at the
	// escalation card.
	answerOnly bool
	needLogin  string
	// panelWidth is the width the user dragged the docked panel to, 0 for the
	// default; composerHeight likewise for the message box, 0 for as tall as its
	// text asks.
	panelWidth     float32
	composerHeight float32
	items          []aiItem
	input          text.Editor
	// attachments wait in the message box for the next question; attaching is how
	// many files are still being read for it.
	attachments []aiAttachment
	attaching   int
	pasted      int         // pictures pasted so far, which numbers their names
	pastedText  int         // text snippets pasted so far, which numbers their names
	confirm     text.Editor // the word a critical action asks to be typed
	run         *aiRun
	approvals   []*aiApproval
	notice      string // why the last send did nothing
	// stopGrace bounds how long a stop waits for the transport to acknowledge
	// the cancel before the run is finished locally; 0 uses aiStopGrace. Tests
	// shrink it.
	stopGrace time.Duration

	// lastUsage is the token accounting of the finished run, totalUsage the
	// running sum over this conversation while the window is open. The
	// provider does not always report usage, so zeros mean unknown.
	lastUsage  llm.Usage
	totalUsage llm.Usage
	lastRun    *aiRunStats
	// pendingRun is the request-level state retained after an Ask leg requests
	// Agent mode. The approval wait and either retry remain one timed request.
	pendingRun        *aiRunStats
	pendingAttachment *llm.Message // private to a single Ask escalation, never stored
	// rename is the conversation-rename dialog's state.
	rename aiRenameDialog

	store      *store.Store
	storeErr   error
	storeTried bool
	settings   aiSettings
	providers  []store.Provider
	models     []store.Model
	// modelProvider and modelName are the model this conversation asks. They
	// follow the settings' default until the user picks one in the workspace;
	// the pick is never stored, so the workspace never changes the settings.
	modelProvider, modelName string
	modelPinned              bool
	// list of saved conversations for the history menu, loaded on demand.
	conversations []store.Conversation

	// mcpAddr and mcpToken are where external agents reach the application and
	// what they must present; empty while the server is not running.
	mcpAddr, mcpToken string
	// agentAudit is the latest calls agents made without the window.
	agentAudit []store.AuditEntry
	// agentTransferRoots are local directories allowed for external MCP transfers.
	agentTransferRoots []string
	// agentSummary caches what the page shows about them.
	agentSummary agentSummary
	// cfg is the settings section's own state (ai_settings.go).
	cfg        aiSettingsUI
	login      *aiCLILogin
	auth       map[string]cli.AuthState
	authChecks map[string]*aiCLIAuthCheck
	// panel is the assistant panel's own state (ai_panel.go).
	panel aiPanel

	// Cached reasoning effort state for current model to avoid per-frame allocations during paint.
	reasoningCachedModel    string
	reasoningCachedConfig   *store.ReasoningConfig
	reasoningCachedDisabled bool
	reasoningCachedLevels   []string
	reasoningCachedOK       bool
}

func (state *State) initAI() {
	state.ai.inbox = &aiInbox{}
	state.ai.backend = &aiBackend{state: state}
	state.ai.settings = defaultAISettings()
	state.ai.panel.scrollToEnd = true
}

func (state *State) closeAI() {
	if state.ai.inbox == nil {
		return
	}
	if state.ai.run != nil {
		state.ai.run.cancel()
		state.ai.run.backend.releaseDesktops()
	}
	if len(state.profileWindows()) == 0 {
		state.closeCodexSessions()
		ocr.Close()
	}
	state.cancelAIHistoryRead()
	state.aiStopCLILogin()
	for _, check := range state.ai.authChecks {
		check.cancel()
	}
	for _, approval := range state.ai.approvals {
		if approval.reply != nil {
			approval.reply <- aiAnswer{}
		}
	}
	state.ai.approvals = nil
	state.cancelAIFetch()
	state.ai.inbox.close()
	state.ai.backend.closeAll()
	if state.ai.store != nil {
		state.ai.historyWrites.Wait()
		_ = state.ai.store.Close()
		state.ai.store = nil
	}
}

// aiStore opens the AI database the first time it is needed. A failure is
// remembered and shown, not retried on every paint.
func (state *State) aiStore() (*store.Store, error) {
	ai := &state.ai
	if ai.store != nil || ai.storeTried {
		return ai.store, ai.storeErr
	}
	ai.storeTried = true
	path := state.options.AIStorePath
	if path == "" {
		path = filepath.Join(filepath.Dir(state.options.StatePath), "ai.db")
	}
	opened, err := store.Open(path)
	if err != nil {
		ai.storeErr = err
		return nil, err
	}
	ai.store = opened
	state.adoptRecordedProviders(opened)
	state.reloadAI()
	return opened, nil
}

// reloadAI reads providers, models and settings from the database.
func (state *State) reloadAI() {
	ai := &state.ai
	if ai.store == nil {
		return
	}
	ai.providers, _ = ai.store.Providers()
	state.aiAdoptKeys()
	state.reloadAISettings()
	read := func(key string, apply func(string)) {
		if value, ok, err := ai.store.Setting(key); err == nil && ok {
			apply(value)
		}
	}
	ai.agentAudit, _ = ai.store.Audit(agentAuditShown)
	ai.agentSummary.lines = nil
	read("ai.mode", func(v string) {
		if v == "agent" {
			ai.mode = agent.ModeAgent
		} else {
			ai.mode = agent.ModeAsk
		}
	})
	// The providers changed, or were just read: the records follow.
	state.save()
}

// reloadAISettings refreshes choices shared by already-open windows. It reads
// only an opened store and never saves or changes a conversation, a running
// request, or a settings dialog's draft.
func (state *State) reloadAISettings() {
	ai := &state.ai
	if ai.store == nil {
		return
	}
	settings := defaultAISettings()
	failed := false
	read := func(key string, apply func(string)) {
		value, ok, err := ai.store.Setting(key)
		if err != nil {
			failed = true
		} else if ok {
			apply(value)
		}
	}
	read("ai.auto_up_to", func(v string) {
		switch v {
		case "medium":
			settings.autoUpTo = risk.Medium
		case "high":
			settings.autoUpTo = risk.High
		default:
			settings.autoUpTo = risk.Low
		}
	})
	read("ai.max_steps", func(v string) {
		if n, err := strconv.Atoi(v); err == nil && n >= aiStepsMin && n <= aiStepsMax {
			settings.maxSteps = n
		}
	})
	read("ai.context_lines", func(v string) {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 && n <= 500 {
			settings.contextLines = n
		}
	})
	read("ai.redact", func(v string) { settings.redact = v != "off" })
	read("ai.attachment_text_mib", func(v string) {
		switch v {
		case "1", "4", "8":
			settings.maxTextBytes, _ = strconv.Atoi(v)
			settings.maxTextBytes <<= 20
		}
	})
	read("ai.history", func(v string) { settings.keepHistory = v != "off" })
	read("ai.desktop_ocr", func(v string) { settings.desktopOCR = ocr.Available && v != "off" })
	read("ai.mcp.enabled", func(v string) { settings.mcpEnabled = v == "on" })
	read("ai.mcp.mode", func(v string) { settings.mcpMode = mcpModeFromSetting(v) })
	read(agentModeSetting, func(v string) { settings.agentMode = mcpModeFromSetting(v) })
	var transferRoots []string
	read(agentTransferRootsSetting, func(v string) { transferRoots = parseTransferRoots(v) })
	// Export client choices live beside the settings in ai.db but not in
	// aiSettings: they change which configuration the page shows, not what the
	// assistant or the MCP servers do.
	read(aiMCPClientSetting, func(v string) { ai.cfg.mcpClient = aiMCPClientFromKey(v) })
	read(aiAgentClientSetting, func(v string) { ai.cfg.agentClient = aiMCPClientFromKey(v) })
	if provider, model, ok, err := ai.store.DefaultModel(); err != nil {
		failed = true
	} else if ok {
		settings.defaultProvider, settings.defaultModel = provider, model
	}
	if !failed {
		ai.settings = settings
		ai.agentTransferRoots = transferRoots
		state.aiApplyScope() // a conversation following the setting follows it mid-request too
	}
	// Model reasoning settings can change in another window while this panel stays open.
	if models, err := ai.store.Models(); err == nil {
		ai.models = models
		// The set can shrink under a page the user left open: the same clamp
		// every write from this window makes, or the page would show nothing
		// and, with too few models for a pager, offer no way back.
		state.aiClampModelPage()
	}
	state.aiSyncModel()
}

// aiVaultUsable reports whether the vault can be read and written right now: it
// exists, and either has no master password or has been unlocked.
func (state *State) aiVaultUsable() bool {
	opened := state.secrets.vault
	return opened != nil && (!opened.NeedsConversion())
}

// aiAdoptKeys moves API keys that older versions left in plaintext in the AI
// database into the vault. A key that cannot be moved now (no vault, or one that
// is locked) keeps working from memory and is tried again on the next load. The
// keys already in the vault are not read here: opening the settings must not
// make the system ask for access to its secret store. aiKeyedProvider reads a
// key when a request needs it.
func (state *State) aiAdoptKeys() {
	ai := &state.ai
	legacy, err := ai.store.LegacyKeys()
	if err != nil {
		legacy = nil
	}
	usable := state.aiVaultUsable()
	for index := range ai.providers {
		provider := &ai.providers[index]
		if key, ok := legacy[provider.ID]; ok {
			provider.APIKey, provider.HasKey = key, true
			if usable && state.secrets.vault.Set(aiKeySecretName(provider.ID), key) == nil {
				if ai.store.SaveProvider(*provider) == nil {
					_ = ai.store.ClearLegacyKey(provider.ID)
				}
			}
		}
	}
}

// aiKeyedProvider returns provider with its API key and proxy password in
// memory. When a secret is in a vault that is locked it asks for the master
// password, runs retry once it has been given, and reports false: nothing may be
// sent without the credentials.
func (state *State) aiKeyedProvider(provider store.Provider, retry func()) (store.Provider, bool) {
	if store.IsCLIKind(provider.Kind) {
		provider.APIKey, provider.HasKey = "", false
		provider.ProxyPassword, provider.HasProxyPassword = "", false
		return provider, true
	}
	needKey := provider.APIKey == "" && provider.HasKey
	needProxyPassword := provider.ProxyURL != "" && provider.HasProxyPassword
	if !needKey && !needProxyPassword {
		return provider, true
	}
	opened := state.secrets.vault
	if opened == nil {
		return provider, true
	}
	if opened.NeedsConversion() {
		state.openVaultUnlock(nil, func() {
			state.reloadAI()
			retry()
		})
		return provider, false
	}
	if needKey {
		if key, found, err := opened.Get(aiKeySecretName(provider.ID)); err == nil && found {
			provider.APIKey = key
		}
	}
	if needProxyPassword {
		if password, found, err := opened.Get(aiProxyPasswordSecretName(provider.ID)); err == nil && found {
			provider.ProxyPassword = password
		}
	}
	return provider, true
}

// aiModel is the provider and model requests go to, or why there is none. It is
// the conversation's choice, not the settings' default.
func (state *State) aiModel() (store.Provider, string, error) {
	ai := &state.ai
	if _, err := state.aiStore(); err != nil {
		return store.Provider{}, "", err
	}
	state.aiSyncModel()
	if !state.aiModelAvailable(ai.modelProvider, ai.modelName) {
		return store.Provider{}, "", errNoAIModel
	}
	for _, provider := range ai.providers {
		if provider.ID == ai.modelProvider && provider.Enabled {
			return provider, ai.modelName, nil
		}
	}
	return store.Provider{}, "", errNoAIModel
}

// aiModelAvailable reports whether the settings let this conversation use the
// model: its provider is on, and the model is switched on. The configured
// default stays available even for a CLI provider with no model row of its own.
func (state *State) aiModelAvailable(providerID, model string) bool {
	if providerID == "" || model == "" {
		return false
	}
	enabledProvider := false
	for _, provider := range state.ai.providers {
		if provider.ID == providerID {
			enabledProvider = provider.Enabled
			break
		}
	}
	if !enabledProvider {
		return false
	}
	for _, entry := range state.ai.models {
		if entry.ProviderID == providerID && entry.Name == model {
			return entry.Enabled || state.aiIsDefault(providerID, model)
		}
	}
	return state.aiIsDefault(providerID, model)
}

// aiFirstEnabledModel is the first switched-on model of a switched-on provider,
// in the store's order, for a window whose default model is gone.
func (state *State) aiFirstEnabledModel() (providerID, model string, ok bool) {
	for _, provider := range state.ai.providers {
		if !provider.Enabled {
			continue
		}
		for _, entry := range state.ai.models {
			if entry.ProviderID == provider.ID && entry.Enabled {
				return entry.ProviderID, entry.Name, true
			}
		}
	}
	return "", "", false
}

// aiSyncModel aligns the conversation's model with the settings. A pick the
// user made in the workspace stays while it is still enabled; otherwise the
// conversation follows the default, or the first enabled model when the default
// is gone. Nothing here writes to the store.
func (state *State) aiSyncModel() {
	ai := &state.ai
	if ai.modelPinned && state.aiModelAvailable(ai.modelProvider, ai.modelName) {
		return
	}
	ai.modelPinned = false
	if state.aiModelAvailable(ai.settings.defaultProvider, ai.settings.defaultModel) {
		ai.modelProvider, ai.modelName = ai.settings.defaultProvider, ai.settings.defaultModel
		return
	}
	if providerID, model, ok := state.aiFirstEnabledModel(); ok {
		ai.modelProvider, ai.modelName = providerID, model
		return
	}
	ai.modelProvider, ai.modelName = "", ""
}

var errNoAIModel = errors.New("no model is set up")

func (state *State) aiProvider(provider store.Provider) llm.Provider {
	if state.options.AIProvider != nil {
		return state.options.AIProvider(provider)
	}
	if store.IsCLIKind(provider.Kind) || !store.ValidProviderKind(provider.Kind) {
		return state.aiCLIProfile(provider).Provider()
	}
	config := llm.Config{
		BaseURL: provider.BaseURL, ModelsURL: provider.ModelsURL,
		APIKey: provider.APIKey, AuthStyle: provider.AuthStyle,
		ProxyURL: provider.ProxyURL, ProxyPassword: provider.ProxyPassword,
	}
	if provider.Kind == store.KindAnthropic {
		return llm.NewAnthropic(config)
	}
	if provider.APIFormat == store.APIFormatResponses {
		return llm.NewOpenAIResponses(config)
	}
	return llm.NewOpenAI(config)
}

// aiGate is the door the assistant's tool calls go through. Its scope starts
// at the conversation's and follows it while the request runs.
func (state *State) aiGate(mode gate.Mode) gate.Gate {
	level := state.aiAutoUpTo()
	return gate.Gate{
		Backend:  state.ai.backend,
		Policy:   risk.Policy{Enabled: true, AutoUpTo: level},
		Scope:    gate.NewScope(level),
		Mode:     mode,
		Approver: state.aiApprover,
	}
}

// aiAutoUpTo is the highest risk this conversation runs without asking: the
// scope picked from the chip, or the setting when none was picked.
func (state *State) aiAutoUpTo() risk.Level {
	if picked := state.ai.autoUpTo; picked != nil {
		return *picked
	}
	return state.ai.settings.autoUpTo
}

// aiSetAutoUpTo picks the scope of this conversation. Picking the setting's own
// scope clears the pick instead of pinning a duplicate, so the chip goes back to
// following the setting. A running request can tighten its scope or move to
// medium. High needs to be chosen before the request starts.
func (state *State) aiSetAutoUpTo(level risk.Level) {
	if level == state.ai.settings.autoUpTo {
		state.ai.autoUpTo = nil
	} else {
		picked := level
		state.ai.autoUpTo = &picked
	}
	state.aiApplyScope()
}

// aiApplyScope updates the running gate without granting it high-risk
// automation after its first action.
func (state *State) aiApplyScope() {
	if run := state.ai.run; run != nil && run.scope != nil {
		level := state.aiAutoUpTo()
		if level < risk.High || run.scope.Level() == risk.High {
			run.scope.Set(level)
		}
	}
}

// aiApprover is called from the agent's goroutine. It shows the question in the
// panel and waits for the user.
func (state *State) aiApprover(ctx context.Context, request gate.Request) (bool, string, error) {
	return state.requestAIApproval(ctx, request, nil)
}

func (state *State) requestAIApproval(ctx context.Context, request gate.Request, window *hubWindow) (bool, string, error) {
	approval := &aiApproval{request: request, reply: make(chan aiAnswer, 1)}
	if !state.aiPost(func(s *State) {
		if ctx.Err() != nil {
			return
		}
		if edit := approval.request.NoteEdit; edit != nil {
			approval.request.Summary, approval.request.SessionLabel = s.noteChangePreview(*edit)
		}
		if window != nil {
			approval.notified = window.notifyApproval()
		}
		s.ai.approvals = append(s.ai.approvals, approval)
		// Opening the panel through its own path also reconciles with an open
		// monitor: a narrow window shows one panel, not two stacked drawers.
		if !approval.notified {
			s.setAIPanelOpen(true)
		}
		s.markToolWaiting()
	}) {
		return false, "", errAIClosed
	}
	select {
	case answer := <-approval.reply:
		return answer.approved, answer.text, nil
	case <-ctx.Done():
		state.aiPost(func(s *State) { s.dropApproval(approval) })
		return false, "", ctx.Err()
	}
}

func (state *State) markToolWaiting() {
	for index := len(state.ai.items) - 1; index >= 0; index-- {
		if state.ai.items[index].kind == aiTool && state.ai.items[index].status == aiToolRunning {
			state.ai.items[index].status = aiToolWaiting
			return
		}
	}
}

func (state *State) dropApproval(approval *aiApproval) {
	ai := &state.ai
	for index, candidate := range ai.approvals {
		if candidate == approval {
			if index == 0 {
				ai.confirm = text.Editor{}
			}
			ai.approvals = slices.Delete(ai.approvals, index, index+1)
			return
		}
	}
}

// aiAnswerApproval gives the user's answer to the first waiting question.
func (state *State) aiAnswerApproval(approved bool) {
	ai := &state.ai
	if len(ai.approvals) == 0 {
		return
	}
	approval := ai.approvals[0]
	typed := ai.confirm.String()
	if approved && approval.request.NeedsText && strings.TrimSpace(typed) != approval.request.Confirm {
		return // the word is not typed yet
	}
	if approval.escalation {
		if ai.run != nil && ai.run.savingHistory {
			ai.run.deferredApproval = &approved
			return
		}
		ai.approvals = slices.Delete(ai.approvals, 0, 1)
		ai.confirm = text.Editor{}
		if approved {
			state.aiApproveEscalation()
		} else {
			state.aiAnswerAfterDecline()
		}
		return
	}
	ai.approvals = ai.approvals[1:]
	ai.confirm = text.Editor{}
	for index := range ai.items {
		if ai.items[index].kind == aiTool && ai.items[index].status == aiToolWaiting {
			ai.items[index].status = aiToolRunning
			break
		}
	}
	approval.reply <- aiAnswer{approved: approved, text: typed}
}

// aiApproveEscalation switches to Agent and retries the user message that is
// already in the history. The Ask run persisted that user message; the Agent
// run therefore continues from it instead of adding a second bubble or a
// dangling escalation tool call.
func (state *State) aiApproveEscalation() {
	ai := &state.ai
	question := ""
	for index := len(ai.history) - 1; index >= 0; index-- {
		if ai.history[index].Role == llm.RoleUser {
			question = strings.TrimSpace(stripContext(ai.history[index].Text))
			break
		}
	}
	if question == "" && ai.pendingAttachment == nil {
		ai.items = append(ai.items, aiItem{kind: aiNotice, text: state.messages.AIPanel.EscalationMissing})
		state.aiFinishPendingRun(aiRunCompleted)
		return
	}
	state.setAIMode(agent.ModeAgent)
	if ai.pendingRun != nil {
		ai.pendingRun.phase = aiRunWaitingModel
		ai.pendingRun.tool = ""
	}
	ai.retry = true
	ai.answerOnly = false
	ai.input = text.Editor{}
	ai.input.Insert(question)
	if !state.aiSend() {
		state.aiFinishPendingRun(aiRunCompleted)
	}
}

// aiAnswerAfterDecline retries the same Ask question with no tools, so declining
// a switch does not leave the reasoning as the last thing the user sees.
func (state *State) aiAnswerAfterDecline() {
	ai := &state.ai
	question := ""
	for index := len(ai.history) - 1; index >= 0; index-- {
		if ai.history[index].Role == llm.RoleUser {
			question = strings.TrimSpace(stripContext(ai.history[index].Text))
			break
		}
	}
	if question == "" && ai.pendingAttachment == nil {
		ai.items = append(ai.items, aiItem{kind: aiNotice, text: state.messages.AIPanel.EscalationMissing})
		state.aiFinishPendingRun(aiRunCompleted)
		return
	}
	if ai.pendingRun != nil {
		ai.pendingRun.phase = aiRunWaitingModel
		ai.pendingRun.tool = ""
	}
	ai.retry = true
	ai.answerOnly = true
	ai.input = text.Editor{}
	ai.input.Insert(question)
	if !state.aiSend() {
		state.aiFinishPendingRun(aiRunCompleted)
	}
}

// aiContext attaches the locked default session's recent text in Ask mode.
// A different visible tab does not change the source of this context.
func (state *State) aiContext() string {
	lines := state.ai.settings.contextLines
	if lines <= 0 {
		return ""
	}
	session, err := state.aiTargetSession()
	if err != nil || session.term == nil {
		return ""
	}
	info := state.aiSessionInfo(session)
	if info.Desktop {
		w, h := 0, 0
		if session.desk != nil {
			w, h = session.desk.width, session.desk.height
		}
		return fmt.Sprintf("\n\n[Remote Desktop of %s (%s): protocol=%s, resolution=%dx%d, ready=%t]\n[Session metadata: session_id=%q %s]",
			session.Title, session.Address, info.Protocol, w, h, info.Ready, sessionHandle(session.ID), gate.SessionHostMetadata(info))
	}
	text := lastLines(session.term.screen.Text(), lines)
	if text == "" {
		return ""
	}
	if state.ai.settings.redact {
		text = agent.Redact(text)
	}
	return fmt.Sprintf("\n\n[Terminal of %s (%s), last lines:]\n[Session metadata: session_id=%q %s]\n%s", session.Title, session.Address, sessionHandle(session.ID), gate.SessionHostMetadata(info), text)
}

func (state *State) aiSessionSummary(references ...gate.SessionInfo) string {
	var b strings.Builder
	target := state.aiTarget()
	desktopTag := func(info gate.SessionInfo) string {
		if !info.Desktop {
			return ""
		}
		proto := info.Protocol
		if proto == "" {
			proto = "desktop"
		}
		return " [graphical remote desktop (" + proto + ")]"
	}
	for index := range state.sessions {
		session := &state.sessions[index]
		if session.term == nil || sessionHandle(session.ID) != target.ID {
			continue
		}
		fmt.Fprintf(&b, "session %s: %s (%s)", sessionHandle(session.ID), session.Title, session.Address)
		fmt.Fprintf(&b, " [locked default; ready=%t]%s %s", aiSessionInfo(session).Ready, desktopTag(target), gate.SessionHostMetadata(target))
		b.WriteByte('\n')
	}
	for _, reference := range references {
		if reference.ID == target.ID {
			continue
		}
		if slices.ContainsFunc(state.ai.extras, func(have gate.SessionInfo) bool { return have.ID == reference.ID }) {
			fmt.Fprintf(&b, "session %s: %s (%s) [selected by the user alongside the default, like an @%s reference; ready=%t]%s %s\n",
				reference.ID, reference.Title, reference.Address, mentionSlug(reference.Title), reference.Ready, desktopTag(reference), gate.SessionHostMetadata(reference))
			continue
		}
		fmt.Fprintf(&b, "session %s: %s (%s) [explicit @%s reference; ready=%t]%s %s\n",
			reference.ID, reference.Title, reference.Address, mentionSlug(reference.Title), reference.Ready, desktopTag(reference), gate.SessionHostMetadata(reference))
	}
	return strings.TrimRight(b.String(), "\n")
}

// aiNoSessionNote tells the model there is no terminal while none is open; the
// prompt above it speaks of the user's visible terminal.
func (state *State) aiNoSessionNote(references ...gate.SessionInfo) string {
	if session, err := state.aiTargetSession(); err == nil && aiSessionInfo(session).Ready {
		return ""
	}
	if len(references) > 0 {
		return "\n\nNo ready default connection is selected. Selected connections and explicit @references listed above may still be used by their exact session IDs when the user asks for operations on them. Never fall back to the active tab."
	}
	return "\n\nNo target connection is selected. No session tools are available. The local note_query tool needs no connection and can be used in Ask or Agent mode when offered. Creating or editing notes with note_edit requires Agent mode. Answer from general knowledge, attached context, or queried notes. Ask the user to select a target connection only for terminal operations."
}

// setAIMode changes Ask/Agent and remembers the choice in the AI database.
// The mode controls whether tools are offered; the risk gate still decides what
// may run.
func (state *State) setAIMode(mode agent.Mode) {
	state.dropEscalationApprovals()
	state.ai.panel.autoMenu = false
	if state.ai.mode == mode {
		return
	}
	state.ai.mode = mode
	name := "ask"
	if mode == agent.ModeAgent {
		name = "agent"
	}
	state.aiPut("ai.mode", name)
}

// dropEscalationApprovals removes Ask-mode switch cards. A manual mode change
// or a new conversation makes them stale; normal gate approvals are left alone.
func (state *State) dropEscalationApprovals() {
	kept := state.ai.approvals[:0]
	removed := false
	for _, approval := range state.ai.approvals {
		if !approval.escalation {
			kept = append(kept, approval)
		} else {
			removed = true
		}
	}
	clear(state.ai.approvals[len(kept):])
	state.ai.approvals = kept
	if removed {
		state.ai.pendingAttachment = nil
		state.aiFinishPendingRun(aiRunCompleted)
	}
}

func (state *State) aiEvent(run *aiRun, event agent.Event) {
	if event.Kind == agent.EventError {
		if state.ai.run == run && event.Text == "cli: login_required" {
			state.ai.needLogin = run.providerID
		}
		event.Text = state.aiCLIError(event.Text)
	}
	ai := &state.ai
	if ai.run != run {
		return
	}
	if event.Usage != (llm.Usage{}) {
		run.stats.usage = run.usageBase.Add(event.Usage)
	}
	run.stats.usageIncomplete = run.stats.usageIncomplete || event.UsageIncomplete
	appendText := func(kind aiItemKind, delta string) {
		if run.open >= 0 && run.open < len(ai.items) && ai.items[run.open].kind == kind {
			item := &ai.items[run.open]
			if run.text == nil || run.text.Len() != len(item.text) {
				// The item was not started here (or the run reused an item):
				// seed the builder with what it already shows.
				run.text = &strings.Builder{}
				run.text.WriteString(item.text)
			}
			run.text.WriteString(delta)
			item.text = run.text.String()
			return
		}
		// A new item gets a new builder: resetting one would overwrite the
		// buffer the previous item's text still points into.
		run.text = &strings.Builder{}
		run.text.WriteString(delta)
		ai.items = append(ai.items, aiItem{kind: kind, text: run.text.String()})
		run.open = len(ai.items) - 1
	}
	switch event.Kind {
	case agent.EventText:
		if run.stats.phase != aiRunStopping {
			run.stats.phase = aiRunAnswering
		}
		appendText(aiAssistant, event.Text)
	case agent.EventReasoning:
		if run.stats.phase != aiRunStopping {
			run.stats.phase = aiRunAnalyzing
		}
		appendText(aiReasoning, event.Text)
	case agent.EventToolStart:
		if run.stats.phase != aiRunStopping {
			run.stats.phase, run.stats.tool = aiRunUsingTool, event.Call.Name
		}
		run.open = -1
		item := aiItem{kind: aiTool, call: event.Call, status: aiToolRunning, targetLabel: state.aiCallTargetLabel(event.Call, run)}
		switch event.Call.Name {
		case "terminal_exec", "terminal_exec_many":
			var args struct {
				Command string `json:"command"`
			}
			if json.Unmarshal([]byte(event.Call.Arguments), &args) == nil {
				item.risk = risk.Classify(args.Command).Level
			}
		case tools.NameDesktopMouse:
			if args, err := tools.DecodeDesktopMouse([]byte(event.Call.Arguments)); err == nil {
				item.risk = gate.ClassifyDesktopMouse(args).Level
			}
		case tools.NameDesktopKeyboard:
			if args, err := tools.DecodeDesktopKeyboard([]byte(event.Call.Arguments)); err == nil {
				item.risk = gate.ClassifyDesktopKeyboard(args).Level
			}
		}
		ai.items = append(ai.items, item)
	case agent.EventToolDone:
		if run.stats.phase != aiRunStopping {
			run.stats.phase = aiRunWaitingModel
		}
		run.open = -1
		for index := len(ai.items) - 1; index >= 0; index-- {
			item := &ai.items[index]
			if item.kind != aiTool || item.call.ID != event.Call.ID {
				continue
			}
			item.result = event.Result.Text
			switch {
			case event.Result.Denied:
				item.status = aiToolDenied
			case event.Result.IsError:
				item.status = aiToolFailed
			default:
				item.status = aiToolDone
				if aiDesktopTool(item.call.Name) {
					state.keepAIDesktopScreenshot(item, event.Result.Images)
				}
			}
			break
		}
	case agent.EventAgentModeRequest:
		run.open = -1
		args, _ := tools.DecodeRequestAgentMode([]byte(event.Call.Arguments))
		reason := strings.TrimSpace(args.Reason)
		summary := strings.TrimSpace(args.Command)
		if summary == "" {
			summary = state.messages.AIPanel.EscalationSummary
		}
		request := gate.Request{Tool: tools.NameRequestAgentMode, Kind: tools.Read, Summary: summary}
		request.Session, request.SessionLabel = run.target.ID, state.aiTargetLabel(run.target)
		if reason != "" {
			request.Assessment.Reasons = []string{reason}
		}
		for index := range ai.approvals {
			if ai.approvals[index].escalation {
				ai.approvals[index].request = request
				return
			}
		}
		ai.approvals = append(ai.approvals, &aiApproval{request: request, escalation: true})
		state.aiMessagesToEnd()
	case agent.EventDone:
		if llm.StopsAtLimit(event.StopReason) {
			// Half an answer must not look like the whole of it.
			ai.items = append(ai.items, aiItem{kind: aiNotice, text: state.messages.AIPanel.AnswerTruncated})
		}
	case agent.EventSteer:
		state.aiDeliverSteer(run)
	case agent.EventError:
		ai.items = append(ai.items, aiItem{kind: aiNotice, text: errorText(event.Text)})
	}
}

// aiUsageText is the token accounting shown under the last answer: the
// finished run, and behind it the running total of the conversation while the
// window is open.
func (state *State) aiUsageText() string {
	m := state.messages.AIPanel
	last := fmt.Sprintf(m.UsageFmt, groupDigits(state.ai.lastUsage.InputTokens), groupDigits(state.ai.lastUsage.OutputTokens))
	if state.ai.lastUsage.CacheReadTokens > 0 {
		last += fmt.Sprintf(m.UsageCachedFmt, groupDigits(state.ai.lastUsage.CacheReadTokens))
	}
	if state.ai.totalUsage.InputTokens > state.ai.lastUsage.InputTokens ||
		state.ai.totalUsage.OutputTokens > state.ai.lastUsage.OutputTokens {
		last += fmt.Sprintf(m.UsageTotalFmt, groupDigits(state.ai.totalUsage.InputTokens), groupDigits(state.ai.totalUsage.OutputTokens))
	}
	return last
}

// groupDigits writes n with a comma every three digits.
func groupDigits(n int) string {
	digits := strconv.Itoa(n)
	if n < 0 {
		return digits
	}
	var out []byte
	for index, digit := range []byte(digits) {
		if index > 0 && (len(digits)-index)%3 == 0 {
			out = append(out, ',')
		}
		out = append(out, digit)
	}
	return string(out)
}

func errorText(s string) string { return strings.TrimSpace(s) }

// aiCurrentModel 返回当前选中的模型（从已常驻内存的模型列表与设置中获取，避免在绘制循环中触发数据库查询）。
func (state *State) aiCurrentModel() *store.Model {
	ai := &state.ai
	if ai.modelName == "" || ai.modelProvider == "" {
		return nil
	}
	for i := range ai.models {
		if ai.models[i].ProviderID == ai.modelProvider && ai.models[i].Name == ai.modelName {
			return &ai.models[i]
		}
	}
	return nil
}

// aiCurrentModelReasoning 返回当前模型及其支持的思考档位列表，以及是否支持思考控制。
func (state *State) aiCurrentModelReasoning() (*store.Model, []string, bool) {
	m := state.aiCurrentModel()
	if m == nil {
		return nil, nil, false
	}
	if state.ai.reasoningCachedModel == m.Name &&
		state.ai.reasoningCachedConfig == m.Reasoning &&
		state.ai.reasoningCachedDisabled == m.ReasoningDisabled {
		return m, state.ai.reasoningCachedLevels, state.ai.reasoningCachedOK
	}

	state.ai.reasoningCachedModel = m.Name
	state.ai.reasoningCachedConfig = m.Reasoning
	state.ai.reasoningCachedDisabled = m.ReasoningDisabled

	if m.ReasoningDisabled {
		state.ai.reasoningCachedLevels, state.ai.reasoningCachedOK = nil, false
		return m, nil, false
	}
	if m.Reasoning != nil && len(m.Reasoning.Levels) > 0 {
		state.ai.reasoningCachedLevels, state.ai.reasoningCachedOK = m.Reasoning.Levels, true
		return m, m.Reasoning.Levels, true
	}
	if inferred := reasoning.InferReasoning(m.Name); inferred != nil && len(inferred.Levels) > 0 {
		state.ai.reasoningCachedLevels, state.ai.reasoningCachedOK = inferred.Levels, true
		return m, inferred.Levels, true
	}
	state.ai.reasoningCachedLevels, state.ai.reasoningCachedOK = nil, false
	return m, nil, false
}

// aiModelReasoningInfo 返回任意模型的思考水平状态：档位列表、默认档位、是否支持思考、是否为用户覆写、是否被用户强制禁用。
func (state *State) aiModelReasoningInfo(m *store.Model) (levels []string, def string, isReasoning bool, isOverride bool, isDisabled bool) {
	if m == nil {
		return nil, "", false, false, false
	}
	if m.ReasoningDisabled {
		return nil, "", false, true, true
	}
	if m.Reasoning != nil && len(m.Reasoning.Levels) > 0 {
		return m.Reasoning.Levels, m.Reasoning.Default, true, true, false
	}
	if inferred := reasoning.InferReasoning(m.Name); inferred != nil && len(inferred.Levels) > 0 {
		return inferred.Levels, inferred.Default, true, false, false
	}
	return nil, "", false, false, false
}

// aiEffectiveReasoningEffort 计算当前请求应该发送给 LLM 的具体思考档位。
func (state *State) aiEffectiveReasoningEffort() string {
	m, levels, ok := state.aiCurrentModelReasoning()
	if !ok || len(levels) == 0 {
		return ""
	}
	override := state.ai.panel.reasoningEffort
	if override != "" && slices.Contains(levels, override) {
		return override
	}
	if m.Reasoning != nil {
		if eff, ok := m.Reasoning.EffectiveLevel(override); ok {
			return eff
		}
	} else if inferred := reasoning.InferReasoning(m.Name); inferred != nil {
		return inferred.Default
	}
	return ""
}

// aiReasoningEffortLabel 返回指定档位的国际化展示名称。
func (state *State) aiReasoningEffortLabel(effort string) string {
	m := state.messages.AIPanel
	switch effort {
	case reasoning.LevelNone:
		return m.ReasoningNone
	case reasoning.LevelMinimal:
		return m.ReasoningMinimal
	case reasoning.LevelLow:
		return m.ReasoningLow
	case reasoning.LevelMedium:
		return m.ReasoningMedium
	case reasoning.LevelHigh:
		return m.ReasoningHigh
	case reasoning.LevelXHigh:
		return m.ReasoningXHigh
	case reasoning.LevelMax:
		return m.ReasoningMax
	case reasoning.LevelDefault:
		return m.ReasoningDefault
	default:
		return m.ReasoningAuto
	}
}
