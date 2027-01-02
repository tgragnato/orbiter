package tui

import (
	"context"
	"fmt"
	"log/slog"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"tgragnato.it/orbiter/internal/portfolio"
	"tgragnato.it/orbiter/internal/portfolio/analytics"
	"tgragnato.it/orbiter/internal/portfolio/data"
	"tgragnato.it/orbiter/internal/portfolio/feed"
	innersignal "tgragnato.it/orbiter/internal/signal"
	"tgragnato.it/orbiter/internal/signal/taa"
)

const (
	tabHoldings     = iota
	tabSignals      // 1
	tabSettings     // 2
	tabLogs         // 3
	tabTransactions // 4
	tabAnalytics    // 5
)

const tabCount = 6

const (
	keyTab      = "tab"
	keyShiftTab = "shift+tab"
)

const chromeLines = 2

// RootModel hosts Tab 1 (holdings), Tab 2 (signals), Tab 3 (settings), Tab 4 (logs), and Tab 5 (transactions).
type RootModel struct {
	holdingsTab     Model
	signalsTab      SignalsTabModel
	settingsTab     SettingsTabModel
	logsTab         LogsTabModel
	transactionsTab TransactionsTabModel
	analyticsTab    AnalyticsTabModel
	activeTab       int
	quitting        bool
	width           int
	height          int

	tabStyle stylesRoot

	// Hot-reload fields — populated via WithYahooProvider / WithUpdater / WithTAAEngine after construction.
	// All are optional; nil means the feature is disabled for that axis.
	yahooProvider *data.YahooProvider  // receives SetAPIKey on settings save
	updater       *feed.Updater        // receives SetBaseCurrency + TriggerBackfill on settings save
	twrEngine     *analytics.TWREngine // used to clear snapshots before the backfill
	taaEngine     *taa.Engine          // receives SetConfig on settings save
	portfolioID   string               // identifies which portfolio's snapshots to clear
}

type stylesRoot struct {
	activeTab   lipgloss.Style
	inactiveTab lipgloss.Style
	help        lipgloss.Style
}

// NewRootModelWithMetrics builds the root model with optional configuration and log channel.
func NewRootModelWithMetrics(
	store portfolio.HoldingsStore,
	readModel innersignal.ReadModel,
	portfolioID string,
	mlEngine MLEngine,
	txStore portfolio.TransactionStore,
	configSvc SettingsService,
	logCh LogChannel,
	twrEngine *analytics.TWREngine,
	baseCurrency string,
) RootModel {
	// Upgrade txStore to a TransactionEditor if the underlying implementation supports it.
	var txEditor TransactionEditor
	if te, ok := txStore.(TransactionEditor); ok {
		txEditor = te
	}

	holdingsTab := NewModelWithAll(store, txStore, portfolioID).WithBaseCurrency(baseCurrency)
	// Enable the watchlist section if the store implements WatchlistStore.
	if ws, ok := store.(portfolio.WatchlistStore); ok {
		holdingsTab = holdingsTab.WithWatchlist(ws)
	}

	return RootModel{
		holdingsTab:     holdingsTab,
		signalsTab:      NewSignalsTabModelWithML(readModel, mlEngine),
		settingsTab:     NewSettingsTabModel(configSvc),
		logsTab:         NewLogsTabModel(logCh),
		transactionsTab: NewTransactionsTabModel(txEditor),
		analyticsTab:    NewAnalyticsTabModel(twrEngine, portfolioID),
		activeTab:       tabHoldings,
		quitting:        false,
		width:           0,
		height:          0,
		tabStyle: stylesRoot{
			activeTab:   lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("33")),
			inactiveTab: lipgloss.NewStyle().Foreground(lipgloss.Color("245")),
			help:        lipgloss.NewStyle().Foreground(lipgloss.Color("245")),
		},
		yahooProvider: nil,
		updater:       nil,
		twrEngine:     twrEngine,
		taaEngine:     nil,
		portfolioID:   portfolioID,
	}
}

// WithYahooProvider enables hot-reloading of the Yahoo API key from the Settings tab.
// Call once after NewRootModelWithMetrics before handing the model to tea.NewProgram.
func (m RootModel) WithYahooProvider(provider *data.YahooProvider) RootModel {
	m.yahooProvider = provider

	return m
}

// WithUpdater enables hot-reloading of the base currency from the Settings tab.
// Call once after NewRootModelWithMetrics before handing the model to tea.NewProgram.
func (m RootModel) WithUpdater(updater *feed.Updater) RootModel {
	m.updater = updater

	return m
}

// WithTAAEngine enables hot-reloading of the TAA broker friction parameters
// from the Settings tab. Call once after NewRootModelWithMetrics.
func (m RootModel) WithTAAEngine(engine *taa.Engine) RootModel {
	m.taaEngine = engine

	return m
}

// Init starts the holdings, signals, and logs tab background processing.
func (m RootModel) Init() tea.Cmd {
	return tea.Batch(m.holdingsTab.Init(), m.signalsTab.Init(), m.logsTab.Init())
}

// Update handles incoming messages and routes them to the appropriate sub-model.
func (m RootModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.quitting {
		return m, nil
	}

	if entry, ok := msg.(LogEntry); ok {
		return updateLogs(m, entry)
	}

	switch msg.(type) {
	case signalsTickMsg, signalsMsg:
		return updateSignals(m, msg)
	}

	if key, ok := msg.(tea.KeyMsg); ok {
		updated, cmd, handled := handleRootKey(m, key)
		if handled {
			return updated, cmd
		}
	}

	if saved, ok := msg.(settingsSavedMsg); ok {
		return m.handleSettingsSaved(saved)
	}

	if _, ok := msg.(txChangedMsg); ok {
		m.holdingsTab.loading = true

		return m, m.holdingsTab.refreshCmd()
	}

	if size, ok := msg.(tea.WindowSizeMsg); ok {
		return updateAllTabSizes(m, size)
	}

	return updateActiveTab(m, msg)
}

func updateLogs(model RootModel, entry LogEntry) (tea.Model, tea.Cmd) {
	updated, cmd := model.logsTab.Update(entry)
	if next, ok := updated.(LogsTabModel); ok {
		model.logsTab = next
	}

	return model, cmd
}

func updateSignals(model RootModel, msg tea.Msg) (tea.Model, tea.Cmd) {
	updated, cmd := model.signalsTab.Update(msg)
	if next, ok := updated.(SignalsTabModel); ok {
		model.signalsTab = next
	}

	return model, cmd
}

func handleRootKey(model RootModel, key tea.KeyMsg) (tea.Model, tea.Cmd, bool) {
	switch key.String() {
	case "ctrl+c", "q":
		model.quitting = true
		model.holdingsTab.quit = true
		model.signalsTab.quit = true
		model.settingsTab.quit = true
		model.logsTab.quit = true

		return model, tea.Quit, true
	case keyTab, "l":
		if !canSwitchTabs(model) {
			return model, nil, false
		}

		model.activeTab = (model.activeTab + 1) % tabCount

		return model, model.initActiveTab(), true
	case keyShiftTab, "h":
		if !canSwitchTabs(model) {
			return model, nil, false
		}

		model.activeTab = (model.activeTab + tabCount - 1) % tabCount

		return model, model.initActiveTab(), true
	default:
		return model, nil, false
	}
}

func canSwitchTabs(model RootModel) bool {
	if model.activeTab == tabHoldings &&
		(model.holdingsTab.mode == modeAddTx || model.holdingsTab.mode == modeAddWatchlist) {
		return false
	}

	return model.activeTab != tabTransactions ||
		(model.transactionsTab.mode != txModeAdding && model.transactionsTab.mode != txModeEditing)
}

func updateAllTabSizes(model RootModel, size tea.WindowSizeMsg) (tea.Model, tea.Cmd) {
	model.width = size.Width
	model.height = size.Height
	tabMsg := tea.WindowSizeMsg{Width: size.Width, Height: max(size.Height-chromeLines, 0)}
	cmds := make([]tea.Cmd, 0, tabCount)

	updated, cmd := model.holdingsTab.Update(tabMsg)
	if tabModel, ok := updated.(Model); ok {
		model.holdingsTab = tabModel
	}

	cmds = append(cmds, cmd)

	updated, cmd = model.signalsTab.Update(tabMsg)
	if tabModel, ok := updated.(SignalsTabModel); ok {
		model.signalsTab = tabModel
	}

	cmds = append(cmds, cmd)

	updated, cmd = model.settingsTab.Update(tabMsg)
	if tabModel, ok := updated.(SettingsTabModel); ok {
		model.settingsTab = tabModel
	}

	cmds = append(cmds, cmd)

	updated, cmd = model.logsTab.Update(tabMsg)
	if tabModel, ok := updated.(LogsTabModel); ok {
		model.logsTab = tabModel
	}

	cmds = append(cmds, cmd)

	updated, cmd = model.transactionsTab.Update(tabMsg)
	if tabModel, ok := updated.(TransactionsTabModel); ok {
		model.transactionsTab = tabModel
	}

	cmds = append(cmds, cmd)

	updated, cmd = model.analyticsTab.Update(tabMsg)
	if tabModel, ok := updated.(AnalyticsTabModel); ok {
		model.analyticsTab = tabModel
	}

	cmds = append(cmds, cmd)

	return model, tea.Batch(cmds...)
}

func updateActiveTab(model RootModel, msg tea.Msg) (tea.Model, tea.Cmd) {
	switch model.activeTab {
	case tabHoldings, tabSignals, tabSettings:
		return updatePrimaryTab(model, msg)
	default:
		return updateSecondaryTab(model, msg)
	}
}

func updatePrimaryTab(model RootModel, msg tea.Msg) (tea.Model, tea.Cmd) {
	switch model.activeTab {
	case tabHoldings:
		updated, cmd := model.holdingsTab.Update(msg)
		if next, ok := updated.(Model); ok {
			model.holdingsTab = next
		}

		return model, cmd
	case tabSignals:
		updated, cmd := model.signalsTab.Update(msg)
		if next, ok := updated.(SignalsTabModel); ok {
			model.signalsTab = next
		}

		return model, cmd
	case tabSettings:
		updated, cmd := model.settingsTab.Update(msg)
		if next, ok := updated.(SettingsTabModel); ok {
			model.settingsTab = next
		}

		return model, cmd
	}

	return model, nil
}

func updateSecondaryTab(model RootModel, msg tea.Msg) (tea.Model, tea.Cmd) {
	switch model.activeTab {
	case tabLogs:
		updated, cmd := model.logsTab.Update(msg)
		if next, ok := updated.(LogsTabModel); ok {
			model.logsTab = next
		}

		return model, cmd
	case tabTransactions:
		updated, cmd := model.transactionsTab.Update(msg)
		if next, ok := updated.(TransactionsTabModel); ok {
			model.transactionsTab = next
		}

		return model, cmd
	case tabAnalytics:
		updated, cmd := model.analyticsTab.Update(msg)
		if next, ok := updated.(AnalyticsTabModel); ok {
			model.analyticsTab = next
		}

		return model, cmd
	}

	return model, nil
}

// View renders the root model including tab bar, help line, and active tab body.
//
//nolint:cyclop,funlen // View switches on active tab; complexity is unavoidable for a multi-tab layout
func (m RootModel) View() string {
	if m.quitting {
		return ""
	}

	tabDefs := []struct {
		label string
		idx   int
	}{
		{"1: Holdings", tabHoldings},
		{"2: Signals", tabSignals},
		{"3: Settings", tabSettings},
		{"4: Logs", tabLogs},
		{"5: Transactions", tabTransactions},
		{"6: Analytics", tabAnalytics},
	}

	tabParts := make([]string, len(tabDefs))
	for idx, td := range tabDefs {
		label := fmt.Sprintf("[%s]", td.label)
		if td.idx == m.activeTab {
			tabParts[idx] = m.tabStyle.activeTab.Render(label)
		} else {
			tabParts[idx] = m.tabStyle.inactiveTab.Render(label)
		}
	}

	//nolint:lll // tab header is intentionally wide; splitting it would hurt readability
	header := tabParts[0] + "  " + tabParts[1] + "  " + tabParts[2] + "  " + tabParts[3] + "  " + tabParts[4] + "  " + tabParts[5]

	const globalNav = "tab/l: next · shift+tab/h: prev · q: quit"

	var tabHint string

	switch m.activeTab {
	case tabHoldings:
		tabHint = m.holdingsTab.NavHint()
	case tabSignals:
		tabHint = m.signalsTab.NavHint()
	case tabSettings:
		tabHint = m.settingsTab.NavHint()
	case tabLogs:
		tabHint = m.logsTab.NavHint()
	case tabTransactions:
		tabHint = m.transactionsTab.NavHint()
	case tabAnalytics:
		tabHint = m.analyticsTab.NavHint()
	}

	helpStr := globalNav
	if tabHint != "" {
		helpStr = globalNav + "  |  " + tabHint
	}

	help := m.tabStyle.help.Render(helpStr)

	var body string

	switch m.activeTab {
	case tabSignals:
		body = m.signalsTab.View()
	case tabSettings:
		body = m.settingsTab.View()
	case tabLogs:
		body = m.logsTab.View()
	case tabTransactions:
		body = m.transactionsTab.View()
	case tabAnalytics:
		body = m.analyticsTab.View()
	default:
		body = m.holdingsTab.View()
	}

	return lipgloss.JoinVertical(lipgloss.Left, header, help, body)
}

// handleSettingsSaved processes a settingsSavedMsg — updating the settings tab UI
// and propagating changed values to live components via hot-reload.
//
//nolint:cyclop,funlen // hot-reload dispatch; extracting each nil-guard adds more indirection than clarity
func (m RootModel) handleSettingsSaved(saved settingsSavedMsg) (tea.Model, tea.Cmd) {
	// Always let the settings tab update its status line.
	updated, settingsCmd := m.settingsTab.Update(saved)
	if next, ok := updated.(SettingsTabModel); ok {
		m.settingsTab = next
	}

	if saved.err != nil {
		return m, settingsCmd
	}

	var cmds []tea.Cmd
	if settingsCmd != nil {
		cmds = append(cmds, settingsCmd)
	}

	// Hot-reload: propagate the new API key into the live Yahoo provider.
	if m.yahooProvider != nil {
		m.yahooProvider.SetAPIKey(saved.apiKey)
	}

	// Hot-reload: propagate the new base currency into the price-feed updater.
	if m.updater != nil && saved.currency != "" {
		m.updater.SetBaseCurrency(saved.currency)
	}

	if engine, ok := m.signalsTab.mlEngine.(interface{ SetBaseCurrency(currency string) }); ok && saved.currency != "" {
		engine.SetBaseCurrency(saved.currency)
	}

	// Reflect the new base currency in the holdings tab (currency suffix in summary bar).
	if saved.currency != "" {
		m.holdingsTab = m.holdingsTab.WithBaseCurrency(saved.currency)
	}

	// Hot-reload TAA broker friction parameters and base currency into the TAA engine.
	if m.taaEngine != nil {
		existingCfg := m.taaEngine.GetConfig()
		newCfg := taa.Config{
			TaxRate:          saved.brokerConfig.TaxRate,
			BrokerFeePercent: saved.brokerConfig.BrokerFeePercent,
			MaxBrokerFee:     saved.brokerConfig.MaxBrokerFee,
			Buffer:           saved.brokerConfig.Buffer,
			Currency:         saved.currency,
		}
		// If currency wasn't changed (empty string can't happen here since it's validated,
		// but defensive: keep existing), preserve the current Currency.
		if newCfg.Currency == "" {
			newCfg.Currency = existingCfg.Currency
		}

		m.taaEngine.SetConfig(newCfg)
	}

	// Recreate the analytics tab so it starts fresh with the new currency context.
	m.analyticsTab = NewAnalyticsTabModel(m.analyticsTab.engine, m.analyticsTab.portfolioID)

	cmds = append(cmds, m.analyticsTab.Init())

	// Asynchronously clear old NAV snapshots and rebuild them in the new currency.
	// The backfill may take a while; it logs progress via slog and is idempotent.
	if m.twrEngine != nil && m.portfolioID != "" {
		twrEngine := m.twrEngine
		portfolioID := m.portfolioID
		updater := m.updater

		cmds = append(cmds, func() tea.Msg {
			ctx := context.Background()

			err := twrEngine.ClearSnapshots(ctx, portfolioID)
			if err != nil {
				slog.Warn("hot-reload: clear snapshots failed", "error", err)
			}

			if updater != nil {
				updater.TriggerBackfill(ctx)
			}

			return nil
		})
	}

	return m, tea.Batch(cmds...)
}

func (m RootModel) initActiveTab() tea.Cmd {
	switch m.activeTab {
	case tabHoldings:
		return m.holdingsTab.Init()
	case tabSignals:
		return m.signalsTab.refreshCmd()
	case tabSettings:
		return m.settingsTab.Init()
	case tabLogs:
		return nil
	case tabTransactions:
		return m.transactionsTab.Init()
	case tabAnalytics:
		return m.analyticsTab.Init()
	}

	return nil
}
