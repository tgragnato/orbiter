package tui

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	lipglosstable "github.com/charmbracelet/lipgloss/table"
	innersignal "tgragnato.it/orbiter/internal/signal"
)

const (
	signalsRefreshInterval = time.Minute
	signalMinHeight        = 3
	signalHeaderRows       = 2
	signalStaleAfter       = 2 * time.Hour
	convictionHighMag      = 0.7
	convictionMidMag       = 0.4
	signalPctMultiplier    = 100.0
)

const (
	currencyEUR = "EUR"
	currencyUSD = "USD"
	currencyGBP = "GBP"
	currencyJPY = "JPY"
	currencyCHF = "CHF"
)

const (
	mlStatusRunning = int32(1)
	mlStatusPaused  = int32(2)
	mlStatusDone    = int32(3)
)

const (
	signalColTime       = 0
	signalColType       = 1
	signalColInstrument = 2
	signalColCV         = 3
	signalColAllocation = 4
	signalColDelta      = 5
)

type signalsTickMsg time.Time

type signalsMsg struct {
	snapshot innersignal.Snapshot
}

type signalRow struct {
	period  string
	message innersignal.Message
	empty   bool
	horizon bool
	result  innersignal.HorizonRow
	at      time.Time
}

// MLEngine is the subset of the background ML engine surface needed by the TUI.
type MLEngine interface {
	// Status returns the current engine status code.
	Status() int32
	// Pause suspends background training.
	Pause()
	// Resume resumes background training.
	Resume()
	// Trigger requests an immediate training run (bypasses the 24-hour interval).
	// No-op when training is already in progress.
	Trigger()
}

// SignalsTabModel renders the signal queue and ML training status in Tab 2.
type SignalsTabModel struct {
	readModel innersignal.ReadModel
	mlEngine  MLEngine
	rows      []signalRow
	snapshot  innersignal.Snapshot
	quit      bool

	width  int
	height int
	offset int

	styles signalStyles
}

type signalStyles struct {
	borderStyle lipgloss.Style // table column separators and header border
	headerStyle lipgloss.Style // column headers
	empty       lipgloss.Style // placeholder when no signals
	status      lipgloss.Style // nav hints
}

// NewSignalsTabModelWithML creates the Tab 2 model with optional ML status.
func NewSignalsTabModelWithML(readModel innersignal.ReadModel, mlEngine MLEngine) SignalsTabModel {
	return SignalsTabModel{
		readModel: readModel,
		mlEngine:  mlEngine,
		rows:      signalRows(emptyHorizonSnapshot(), time.Now().UTC()),
		snapshot:  emptyHorizonSnapshot(),
		quit:      false,
		width:     0,
		height:    0,
		offset:    0,
		styles: signalStyles{
			borderStyle: lipgloss.NewStyle().Foreground(lipgloss.Color("240")),
			headerStyle: lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("252")),
			empty:       lipgloss.NewStyle().Foreground(lipgloss.Color("244")),
			status:      lipgloss.NewStyle().Foreground(lipgloss.Color("242")),
		},
	}
}

// Init starts the signals refresh ticker and loads initial signals.
func (m SignalsTabModel) Init() tea.Cmd {
	return tea.Batch(signalsTickCmd(), m.refreshCmd())
}

// Update handles incoming messages for the signals tab.
//
//nolint:cyclop // signals tab dispatch; complexity is inherent in scroll+ML controls
func (m SignalsTabModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.quit {
		return m, nil
	}

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.offset = min(m.offset, m.maxOffset())

		return m, nil

	case tea.KeyMsg:
		switch msg.String() {
		// ML engine controls.
		case "p":
			if m.mlEngine != nil {
				if m.mlEngine.Status() == mlStatusRunning {
					m.mlEngine.Pause()
				} else if m.mlEngine.Status() == mlStatusPaused {
					m.mlEngine.Resume()
				}
			}
		case "r":
			if m.mlEngine != nil {
				m.mlEngine.Trigger()
			}
		// Scroll controls.
		case "up", "k":
			if m.offset > 0 {
				m.offset--
			}
		case keyDown, "j":
			maxOff := m.maxOffset()
			if m.offset < maxOff {
				m.offset++
			}
		case "g":
			m.offset = 0
		case "G":
			m.offset = m.maxOffset()
		}

	case signalsTickMsg:
		return m, tea.Batch(signalsTickCmd(), m.refreshCmd())

	case signalsMsg:
		if msg.snapshot.Revision < m.snapshot.Revision {
			return m, nil
		}

		m.snapshot = msg.snapshot
		m.rows = signalRows(m.snapshot, time.Now().UTC())
		// Clamp scroll offset after a refresh so it never exceeds the new range.
		maxOff := m.maxOffset()
		if m.offset > maxOff {
			m.offset = maxOff
		}

		return m, nil
	}

	return m, nil
}

// NavHint returns the context-sensitive hint string that the root model merges
// into its global help line when the Signals tab is active.
func (m SignalsTabModel) NavHint() string {
	var parts []string

	if m.mlEngine != nil {
		label := mlStatusLabel(m.mlEngine.Status())
		parts = append(parts, fmt.Sprintf("ML: %s · p: pause/resume · r: run now", label))
	}

	nav := "↑/↓ scroll · g top · G bottom"

	total, end := 0, 0

	_, visibleEnd := m.visibleRange()
	for i := range m.rows {
		row := &m.rows[i]
		if !row.empty {
			total++

			if i >= m.offset && i < visibleEnd {
				end++
			}
		}
	}

	if total > 0 {
		scrollHint := ""
		if m.offset > 0 && visibleEnd < len(m.rows) {
			scrollHint = fmt.Sprintf(" ↓ %d more below", len(m.rows)-visibleEnd)
		}

		label := "signals"
		if m.snapshot.MultiHorizon {
			label = "results"
		}

		nav = fmt.Sprintf("%d/%d %s · %s%s", end, total, label, nav, scrollHint)
	}

	parts = append(parts, nav)

	return strings.Join(parts, "  |  ")
}

// View renders the signals table.
func (m SignalsTabModel) View() string {
	if m.quit {
		return ""
	}

	start, end := m.visibleRange()
	visibleRows := m.rows[start:end]

	return m.renderSignalTable(visibleRows)
}

func (m SignalsTabModel) renderSignalTable(visibleRows []signalRow) string {
	rows := signalTableRows(visibleRows)

	headerStyle := m.styles.headerStyle
	borderStyle := m.styles.borderStyle

	tbl := lipglosstable.New().
		BorderTop(false).
		BorderBottom(false).
		BorderLeft(false).
		BorderRight(false).
		BorderHeader(true).
		BorderColumn(true).
		BorderStyle(borderStyle).
		Headers("Period", "Time", "Type", "Instrument", "cv", "Allocation", "Δ").
		Rows(rows...).
		StyleFunc(func(row, col int) lipgloss.Style {
			return m.tableCellStyle(row, col, visibleRows, headerStyle)
		})

	if m.width > 0 {
		tbl = tbl.Width(m.width)
	}

	return addPeriodSeparators(tbl.String(), visibleRows)
}

func addPeriodSeparators(rendered string, visibleRows []signalRow) string {
	lines := strings.Split(strings.TrimSuffix(rendered, "\n"), "\n")
	if len(lines) <= signalHeaderRows {
		return rendered
	}

	tableLines := make([]string, 0, len(lines)+len(visibleRows))
	tableLines = append(tableLines, lines[:signalHeaderRows]...)

	for idx := range visibleRows {
		row := &visibleRows[idx]
		if idx > 0 && row.period != visibleRows[idx-1].period {
			tableLines = append(tableLines, lines[signalHeaderRows-1])
		}

		lineIdx := idx + signalHeaderRows
		if lineIdx < len(lines) {
			tableLines = append(tableLines, lines[lineIdx])
		}
	}

	output := strings.Join(tableLines, "\n")
	if strings.HasSuffix(rendered, "\n") {
		output += "\n"
	}

	return output
}

func (m SignalsTabModel) tableCellStyle(
	row, col int,
	visibleRows []signalRow,
	headerStyle lipgloss.Style,
) lipgloss.Style {
	if row == lipglosstable.HeaderRow || col == 0 {
		return headerStyle
	}

	if row >= len(visibleRows) {
		return lipgloss.NewStyle()
	}

	current := &visibleRows[row]
	switch {
	case current.empty:
		return m.styles.empty
	case current.horizon && !current.result.HasSignal:
		if col == signalColCV+1 && current.result.Available {
			return signalConvictionStyle(current.result.Conviction)
		}

		return m.styles.empty
	default:
		return signalCellStyle(current.message, col-1)
	}
}

func signalTableRows(visibleRows []signalRow) [][]string {
	rows := make([][]string, len(visibleRows))
	for idx := range visibleRows {
		rows[idx] = signalTableRowData(&visibleRows[idx])
	}

	return rows
}

func signalTableRowData(row *signalRow) []string {
	switch {
	case row.empty:
		return []string{row.period, "No signals", "", "", "", "", ""}
	case row.horizon && !row.result.HasSignal:
		score := "—"
		if row.result.Available {
			score = fmt.Sprintf("%+.2f", row.result.Conviction)
		}

		return []string{
			row.period, row.at.Format("2006-01-02 15:04:05"), row.result.Status,
			row.result.Instrument, score, "—", "—",
		}
	default:
		return append([]string{row.period}, signalTableRow(row.message)...)
	}
}

func (m SignalsTabModel) visibleLines() int {
	if m.height < signalMinHeight {
		return 1
	}

	return max(1, m.height-signalHeaderRows)
}

func (m SignalsTabModel) visibleRange() (int, int) {
	start := min(m.offset, len(m.rows))

	return start, m.visibleEnd(start)
}

func (m SignalsTabModel) visibleEnd(start int) int {
	end, used := start, 0
	for end < len(m.rows) {
		lines := 1
		if end > start && m.rows[end].period != m.rows[end-1].period {
			lines++
		}

		if used+lines > m.visibleLines() {
			break
		}

		used += lines
		end++
	}

	if end == start && start < len(m.rows) {
		return start + 1
	}

	return end
}

func (m SignalsTabModel) maxOffset() int {
	for start := range m.rows {
		if m.visibleEnd(start) == len(m.rows) {
			return start
		}
	}

	return 0
}

func (m SignalsTabModel) refreshCmd() tea.Cmd {
	if m.readModel == nil {
		return func() tea.Msg { return signalsMsg{snapshot: emptyHorizonSnapshot()} }
	}

	return func() tea.Msg {
		snapshot := m.readModel.Snapshot()

		return signalsMsg{snapshot: snapshot}
	}
}

func signalRows(snapshot innersignal.Snapshot, now time.Time) []signalRow {
	if snapshot.MultiHorizon {
		return horizonSignalRows(snapshot, now)
	}

	rows := currentSignalRows(snapshot, now)

	return append(rows, historySignalRows(sortedMessages(snapshot.History), now)...)
}

func currentSignalRows(snapshot innersignal.Snapshot, now time.Time) []signalRow {
	label := "Current"

	switch {
	case snapshot.Error != "":
		label = "Current (error)"
	case !snapshot.EvaluatedAt.IsZero() && now.Sub(snapshot.EvaluatedAt) > signalStaleAfter:
		label = "Current (stale)"
	}

	return signalSectionRows(label, sortedMessages(snapshot.Current))
}

func historySignalRows(history []innersignal.Message, now time.Time) []signalRow {
	windows := []struct {
		label    string
		duration time.Duration
	}{
		{"History 24h", 24 * time.Hour},
		{"History 7d", 7 * 24 * time.Hour},
		{"History 30d", 30 * 24 * time.Hour},
	}

	rows := make([]signalRow, 0, len(history)*len(windows)+len(windows))

	for _, window := range windows {
		cutoff := now.Add(-window.duration)

		var messages []innersignal.Message

		for i := range history {
			message := &history[i]
			if !message.CreatedAt.Before(cutoff) && !message.CreatedAt.After(now) {
				messages = append(messages, *message)
			}
		}

		rows = append(rows, signalSectionRows(window.label, messages)...)
	}

	return rows
}

func sortedMessages(messages []innersignal.Message) []innersignal.Message {
	result := append([]innersignal.Message(nil), messages...)
	slices.SortStableFunc(result, func(a, b innersignal.Message) int {
		if c := b.CreatedAt.Compare(a.CreatedAt); c != 0 {
			return c
		}

		return cmp.Compare(a.Instrument, b.Instrument)
	})

	return result
}

func signalSectionRows(period string, messages []innersignal.Message) []signalRow {
	if len(messages) == 0 {
		return []signalRow{emptySignalRow(period)}
	}

	rows := make([]signalRow, 0, len(messages))
	for i := range messages {
		rows = append(rows, newSignalRow(period, messages[i], false, false, emptyHorizonRow(), time.Time{}))
	}

	return rows
}

func horizonSignalRows(snapshot innersignal.Snapshot, now time.Time) []signalRow {
	suffix := ""
	if snapshot.Error != "" {
		suffix = " (error)"
	} else if !snapshot.EvaluatedAt.IsZero() && now.Sub(snapshot.EvaluatedAt) > signalStaleAfter {
		suffix = " (stale)"
	}

	var rows []signalRow
	for i := range snapshot.Current {
		rows = append(rows, newSignalRow("Core"+suffix, snapshot.Current[i], false, false, emptyHorizonRow(), time.Time{}))
	}

	for _, horizon := range snapshot.Horizons {
		for i := range horizon.Rows {
			result := &horizon.Rows[i]
			rows = append(rows, newSignalRow(horizon.Name+suffix, result.Signal, false, true, *result, snapshot.EvaluatedAt))
		}
	}

	if len(rows) == 0 {
		rows = append(rows, emptySignalRow(strings.TrimSpace(suffix)))
	}

	return rows
}

func emptySignalRow(period string) signalRow {
	var message innersignal.Message

	return newSignalRow(period, message, true, false, emptyHorizonRow(), time.Time{})
}

func emptyHorizonRow() innersignal.HorizonRow {
	var result innersignal.HorizonRow

	return result
}

func newSignalRow(
	period string,
	message innersignal.Message,
	empty, horizon bool,
	result innersignal.HorizonRow,
	at time.Time,
) signalRow {
	return signalRow{
		period: period, message: message, empty: empty, horizon: horizon, result: result, at: at,
	}
}

func emptyHorizonSnapshot() innersignal.Snapshot {
	return innersignal.Snapshot{
		Current: nil, History: nil, Horizons: nil, MultiHorizon: true,
		EvaluatedAt: time.Time{}, Error: "", Revision: 0,
	}
}

// signalTableRow converts a Message into a table row (plain strings, no ANSI).
// Styling is applied separately via signalCellStyle so lipgloss/table can
// measure column widths correctly.
func signalTableRow(msg innersignal.Message) []string {
	timestamp := msg.CreatedAt.Format("2006-01-02 15:04:05")
	typ := signalTypeLabel(msg)
	instr := msg.Instrument

	switch msg.Type {
	case innersignal.TypeCorePMCFloorAlert:
		return []string{
			timestamp, typ, instr,
			"—",
			fmt.Sprintf("mkt %.4f", msg.MarketPrice),
			fmt.Sprintf("pmc %.4f", msg.PMC),
		}
	case innersignal.TypeBuy, innersignal.TypeSell, innersignal.TypeRebalance:
		return []string{
			timestamp, typ, instr,
			fmt.Sprintf("%+.2f", msg.Conviction),
			signalWeightsLabel(msg),
			fmt.Sprintf("%+.0f%s", msg.Delta, currencySymbol(msg.Currency)),
		}
	default:
		return []string{
			timestamp, typ, instr,
			fmt.Sprintf("%+.2f", msg.Conviction),
			signalWeightsLabel(msg),
			fmt.Sprintf("%+.0f%s", msg.Delta, currencySymbol(msg.Currency)),
		}
	}
}

// signalCellStyle returns the lipgloss style for a given cell position.
func signalCellStyle(msg innersignal.Message, col int) lipgloss.Style {
	switch col {
	case signalColTime:
		return lipgloss.NewStyle().Foreground(lipgloss.Color("242"))
	case signalColType:
		return lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("212"))
	case signalColInstrument:
		return lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("255"))
	case signalColCV:
		if msg.Type == innersignal.TypeCorePMCFloorAlert {
			return lipgloss.NewStyle().Foreground(lipgloss.Color("242"))
		}

		return signalConvictionStyle(msg.Conviction)
	case signalColAllocation:
		if msg.Type == innersignal.TypeCorePMCFloorAlert {
			return lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("214"))
		}

		return lipgloss.NewStyle().Foreground(lipgloss.Color("250"))
	case signalColDelta:
		if msg.Type == innersignal.TypeCorePMCFloorAlert {
			return lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("214"))
		}

		return signalDeltaStyle(msg.Delta)
	}

	return lipgloss.NewStyle()
}

// signalTypeLabel returns a display-friendly short label for each signal type.
// BUY is rendered as LONG or SHORT depending on conviction sign: positive conviction
// means a long entry, negative means a short entry.
func signalTypeLabel(msg innersignal.Message) string {
	switch msg.Type {
	case innersignal.TypeBuy:
		if msg.Conviction < 0 {
			return "SHORT"
		}

		return "LONG"
	case innersignal.TypeSell:
		return "SELL"
	case innersignal.TypeRebalance:
		return "REBALANCE"
	case innersignal.TypeCorePMCFloorAlert:
		return "PMC ALERT"
	default:
		return string(msg.Type)
	}
}

// signalConvictionStyle maps conviction magnitude to a color:
//   - |cv| ≥ 0.7 → bold green (long) / bold red (short)
//   - |cv| ≥ 0.4 → green / red
//   - |cv| < 0.4 → yellow (weak conviction)
func signalConvictionStyle(conviction float64) lipgloss.Style {
	abs := math.Abs(conviction)
	switch {
	case abs >= convictionHighMag && conviction >= 0:
		return lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("82"))
	case abs >= convictionHighMag:
		return lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("203"))
	case abs >= convictionMidMag && conviction >= 0:
		return lipgloss.NewStyle().Foreground(lipgloss.Color("78"))
	case abs >= convictionMidMag:
		return lipgloss.NewStyle().Foreground(lipgloss.Color("167"))
	default:
		return lipgloss.NewStyle().Foreground(lipgloss.Color("220"))
	}
}

// signalDeltaStyle returns green for inflows (buy) and red for outflows (sell).
func signalDeltaStyle(delta float64) lipgloss.Style {
	if delta >= 0 {
		return lipgloss.NewStyle().Foreground(lipgloss.Color("82"))
	}

	return lipgloss.NewStyle().Foreground(lipgloss.Color("203"))
}

// signalWeightsLabel formats the allocation change for the Allocation column.
// BUY shows only the target (entering from zero); SELL shows only current (exiting to zero);
// REBALANCE shows the full before→after transition.
func signalWeightsLabel(msg innersignal.Message) string {
	switch msg.Type {
	case innersignal.TypeBuy:
		return fmt.Sprintf("%5.1f%% → %5.1f%%", 0.0, msg.TargetWeight*signalPctMultiplier)
	case innersignal.TypeSell:
		return fmt.Sprintf("%5.1f%% →", msg.CurrentWeight*signalPctMultiplier)
	case innersignal.TypeRebalance:
		return fmt.Sprintf("%5.1f%% → %5.1f%%", msg.CurrentWeight*signalPctMultiplier, msg.TargetWeight*signalPctMultiplier)
	case innersignal.TypeCorePMCFloorAlert:
		return ""
	default:
		return ""
	}
}

// currencySymbol maps an ISO 4217 code to its common display symbol.
// Falls back to the code itself for unknown currencies.
func currencySymbol(code string) string {
	switch code {
	case currencyEUR:
		return "€"
	case currencyUSD:
		return "$"
	case currencyGBP:
		return "£"
	case currencyJPY:
		return "¥"
	case currencyCHF:
		return "Fr"
	default:
		if code == "" {
			return "€" // legacy signals without currency stamped
		}

		return code
	}
}

func mlStatusLabel(status int32) string {
	switch status {
	case mlStatusRunning:
		return "running"
	case mlStatusPaused:
		return "paused"
	case mlStatusDone:
		return "done"
	default:
		return "idle"
	}
}

func signalsTickCmd() tea.Cmd {
	return tea.Tick(signalsRefreshInterval, func(tick time.Time) tea.Msg { return signalsTickMsg(tick) })
}
