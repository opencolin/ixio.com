package tui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/yetone/magpie/internal/launcher"
	"github.com/yetone/magpie/internal/provider"
)

// The launcher is what `ixio` with no arguments opens: three panes, Agent,
// Model and Sandbox, each with what can be picked there, and Enter starts
// the agent. The panes open on the last start's picks, so Enter alone
// repeats it. The settings pages are one key away (s).

// LauncherResult is what the launcher was closed with.
type LauncherResult struct {
	Choice launcher.Choice
	// Start: Enter started Choice. Otherwise the launcher was left, Settings
	// asks for the settings pages, or SetUp for Choice's sandbox to be set up
	// before a start there.
	Start    bool
	Settings bool
	SetUp    bool
}

type launchPane int

const (
	paneAgent launchPane = iota
	paneModel
	paneSandbox
)

// launchMode is what the keys do.
type launchMode int

const (
	launchPick   launchMode = iota // the panes
	launchFind                     // typing in the Model pane's search
	launchAddWho                   // adding a provider: which
	launchAddKey                   // adding a provider: its key
)

// maxFound is how many of a provider's whole catalogue a search lists; the
// rest is a word more away.
const maxFound = 200

type launcherModel struct {
	w, h int

	st        launcher.State
	agents    []launcher.AgentRow
	models    []launcher.ModelRow // served to the agent now
	catalogue []launcher.ModelRow // the rest of the providers' lists, read at the first search
	hasCat    bool
	sandboxes []launcher.Sandbox
	checking  bool

	focus launchPane
	cur   [3]int
	mode  launchMode
	// sbMoved: the Sandbox cursor was moved by the user, so the sandboxes read
	// in the background don't put it back on the last start's
	sbMoved bool

	find   textinput.Model
	found  []launcher.ModelRow
	before int // the Model cursor a search left to

	// adding a provider
	presets []provider.PresetDef
	who     textinput.Model
	whoList []provider.PresetDef
	whoCur  int
	adding  provider.Provider
	key     textinput.Model

	flash   string
	flashOK bool

	result LauncherResult
}

// RunLauncher opens the launcher and answers what the user did with it. It
// opens on the last start's picks, or on at's when it has any: the ones the
// launcher was left with to set their sandbox up.
func RunLauncher(at launcher.Choice) (LauncherResult, error) {
	m := newLauncher(at)
	final, err := tea.NewProgram(m, tea.WithAltScreen()).Run()
	if err != nil {
		return LauncherResult{}, err
	}
	return final.(launcherModel).result, nil
}

func newLauncher(at launcher.Choice) launcherModel {
	st := launcher.Load()
	if at.Agent != "" {
		st.Models[at.Agent] = at.Model
	}
	m := launcherModel{st: st, w: 100, h: 30, checking: true}
	m.agents = launcher.Agents(st)
	// the sandboxes are asked in the background (Docker takes a moment): the
	// rows are there at once
	for _, id := range launcher.SandboxIDs() {
		sb, _ := launcher.SandboxOf(id)
		switch id {
		case "here":
		case "e2b", "daytona":
			sb.Ready, sb.Needs = false, "not available yet"
		default:
			sb.Ready, sb.Needs, sb.Setup = false, "checking…", ""
		}
		m.sandboxes = append(m.sandboxes, sb)
	}
	m.focus = paneModel
	if at.Agent != "" {
		m.cur[paneAgent] = max(0, slices.IndexFunc(m.agents, func(a launcher.AgentRow) bool { return a.ID == at.Agent }))
		// as if just moved there: it stays under the cursor when it still isn't
		// set up, to be tried again
		m.focus, m.sbMoved = paneSandbox, true
		m.cur[paneSandbox] = max(0, slices.IndexFunc(m.sandboxes, func(s launcher.Sandbox) bool { return s.ID == at.Sandbox }))
	}
	m.loadModels(true)
	if r := m.model(); at.Model != "" && (r == nil || r.Ref != at.Model) {
		// picked from a provider's whole list, not served yet: still the pick
		cat := launcher.Catalogue(m.models)
		if i := slices.IndexFunc(cat, func(x launcher.ModelRow) bool { return x.Ref == at.Model }); i >= 0 {
			m.models = append([]launcher.ModelRow{cat[i]}, m.models...)
			m.cur[paneModel] = 0
		}
	}
	return m
}

// loadModels reads the models served to the agent picked, and puts the model
// cursor on the one last started on (first: on the first load of an agent).
func (m *launcherModel) loadModels(last bool) {
	m.models, m.catalogue, m.hasCat = nil, nil, false
	a := m.agent()
	if a == nil {
		return
	}
	rows, err := launcher.Models(a.ID)
	if err != nil {
		m.say(err.Error(), false)
		return
	}
	m.models = rows
	m.cur[paneModel] = 0
	if !last {
		return
	}
	want := m.st.Models[a.ID]
	for i, r := range rows {
		if want != "" && r.Ref == want || want == "" && r.Now {
			m.cur[paneModel] = i
			break
		}
	}
}

func (m *launcherModel) agent() *launcher.AgentRow {
	if len(m.agents) == 0 {
		return nil
	}
	return &m.agents[clamp(m.cur[paneAgent], len(m.agents))]
}

// model is the row under the Model cursor, nil when there is none; while
// searching, the one among those found.
func (m *launcherModel) model() *launcher.ModelRow {
	rows := m.models
	if m.mode == launchFind {
		rows = m.found
	}
	if len(rows) == 0 {
		return nil
	}
	return &rows[clamp(m.cur[paneModel], len(rows))]
}

func (m *launcherModel) sandbox() launcher.Sandbox {
	return m.sandboxes[clamp(m.cur[paneSandbox], len(m.sandboxes))]
}

func (m *launcherModel) say(text string, ok bool) { m.flash, m.flashOK = text, ok }

type sandboxesMsg []launcher.Sandbox

func sandboxesCmd() tea.Msg { return sandboxesMsg(launcher.Sandboxes()) }

func (m launcherModel) Init() tea.Cmd {
	return tea.Batch(sandboxesCmd, fetchModelsCmd)
}

func (m launcherModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		return m, nil
	case sandboxesMsg:
		was := m.sandbox().ID
		m.sandboxes, m.checking = msg, false
		// the last start's sandbox, when it is ready; else the one under the
		// cursor stays, and stays when the user moved the cursor meanwhile
		wants := []string{m.st.Sandbox, was}
		if m.sbMoved {
			wants = []string{was}
		}
		for _, want := range wants {
			if i := slices.IndexFunc(m.sandboxes, func(s launcher.Sandbox) bool { return s.ID == want && s.Ready }); i >= 0 {
				m.cur[paneSandbox] = i
				break
			}
		}
		return m, nil
	case modelsMsg:
		// an account's list came in: the models as they are now, the row under
		// the cursor kept under it, in the list the cursor is in (the served
		// models, or the ones found while searching)
		var keep *launcher.ModelRow
		if r := m.model(); r != nil {
			c := *r // loadModels makes a new list: this is not a place in it
			keep = &c
		}
		m.loadModels(false)
		if m.mode == launchFind {
			// the search goes on over the lists as they are now
			m.catalogue, m.hasCat = launcher.Catalogue(m.models), true
			m.before = clamp(m.before, len(m.models))
			m.cur[paneModel] = 0
			m.refind()
			if keep != nil {
				if i := slices.IndexFunc(m.found, func(x launcher.ModelRow) bool { return x.Ref == keep.Ref }); i >= 0 {
					m.cur[paneModel] = i
				}
			}
			return m, nil
		}
		if keep != nil {
			if i := slices.IndexFunc(m.models, func(x launcher.ModelRow) bool { return x.Ref == keep.Ref }); i >= 0 {
				m.cur[paneModel] = i
			} else if !keep.Added {
				// a model picked from a provider's whole list, not served yet,
				// stays the pick
				m.models = append([]launcher.ModelRow{*keep}, m.models...)
				m.cur[paneModel] = 0
			}
		}
		return m, nil
	case flashMsg:
		m.say(msg.text, msg.ok)
		m.loadModels(true)
		return m, nil
	case tea.KeyMsg:
		return m.keys(msg)
	}
	return m, nil
}

func (m launcherModel) keys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	if k == "ctrl+c" {
		return m, tea.Quit
	}
	switch m.mode {
	case launchFind:
		return m.findKey(msg)
	case launchAddWho:
		return m.addWhoKey(msg)
	case launchAddKey:
		return m.addKeyKey(msg)
	}
	m.flash = ""
	switch k {
	case "q", "esc":
		return m, tea.Quit
	case "enter":
		return m.start()
	case "left", "h", "shift+tab":
		m.focus = (m.focus + 2) % 3
	case "right", "l", "tab":
		m.focus = (m.focus + 1) % 3
	case "up", "k":
		m.move(-1)
	case "down", "j":
		m.move(1)
	case "pgup":
		m.move(-10)
	case "pgdown":
		m.move(10)
	case "home", "g":
		m.move(-1 << 20)
	case "end", "G":
		m.move(1 << 20)
	case "/":
		return m.startFind(), nil
	case "a":
		return m.startAdd(), nil
	case "s":
		m.result = LauncherResult{Settings: true}
		return m, tea.Quit
	}
	return m, nil
}

// move puts the cursor of the pane in focus n rows on.
func (m *launcherModel) move(n int) {
	rows := m.paneLen(m.focus)
	if rows == 0 {
		return
	}
	i := clamp(m.cur[m.focus]+n, rows)
	if i == m.cur[m.focus] {
		return
	}
	m.cur[m.focus] = i
	switch m.focus {
	case paneAgent:
		m.loadModels(true)
	case paneSandbox:
		m.sbMoved = true
	}
}

func (m launcherModel) paneLen(p launchPane) int {
	switch p {
	case paneAgent:
		return len(m.agents)
	case paneModel:
		return len(m.models)
	}
	return len(m.sandboxes)
}

// start closes the launcher on the three picks, to start them or to set their
// sandbox up first, or says why it can't.
func (m launcherModel) start() (tea.Model, tea.Cmd) {
	a, r, sb := m.agent(), m.model(), m.sandbox()
	switch {
	case a == nil:
		m.say("No agent is installed here yet: "+strings.Join(launcher.InstallHints(), " · "), false)
		return m, nil
	case r == nil:
		m.say("No model yet: press a to add a provider", false)
		return m, nil
	case !sb.Ready && sb.Setup == "":
		m.say(sb.Name+" isn't ready: "+sb.Needs, false)
		return m, nil
	case sb.Remote && r.RemoteRefusal() != "":
		m.say(r.RemoteRefusal(), false)
		return m, nil
	}
	m.result = LauncherResult{Start: sb.Ready, SetUp: !sb.Ready, Choice: launcher.Choice{Agent: a.ID, Model: r.Ref, Sandbox: sb.ID}}
	return m, tea.Quit
}

// ---- search ----------------------------------------------------------------

func (m launcherModel) startFind() launcherModel {
	if a := m.agent(); a == nil {
		return m
	}
	if !m.hasCat {
		m.catalogue, m.hasCat = launcher.Catalogue(m.models), true
	}
	m.focus, m.mode, m.before = paneModel, launchFind, m.cur[paneModel]
	m.find = newInput("a model, or part of its name")
	m.refind()
	return m
}

// refind lists the models whose name has every word typed: the ones served
// first, then the providers' whole lists.
func (m *launcherModel) refind() {
	words := strings.Fields(strings.ToLower(m.find.Value()))
	has := func(r launcher.ModelRow) bool {
		hay := strings.ToLower(r.Label + " " + r.Ref + " " + r.ProviderName)
		for _, w := range words {
			if !strings.Contains(hay, w) {
				return false
			}
		}
		return true
	}
	m.found = m.found[:0]
	for _, r := range m.models {
		if has(r) {
			m.found = append(m.found, r)
		}
	}
	for _, r := range m.catalogue {
		if len(m.found) >= maxFound {
			break
		}
		if len(words) > 0 && has(r) {
			m.found = append(m.found, r)
		}
	}
	m.cur[paneModel] = clamp(m.cur[paneModel], len(m.found))
	if m.cur[paneModel] < 0 || m.cur[paneModel] >= len(m.found) {
		m.cur[paneModel] = 0
	}
}

func (m launcherModel) findKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.mode = launchPick
		m.cur[paneModel] = m.before
		return m, nil
	case "enter":
		m.mode = launchPick
		if len(m.found) == 0 {
			m.cur[paneModel] = m.before
			return m, nil
		}
		r := m.found[clamp(m.cur[paneModel], len(m.found))]
		// a model not served yet is put first, and added when it is started
		if i := slices.IndexFunc(m.models, func(x launcher.ModelRow) bool { return x.Ref == r.Ref }); i >= 0 {
			m.cur[paneModel] = i
		} else {
			m.models = append([]launcher.ModelRow{r}, m.models...)
			m.cur[paneModel] = 0
		}
		return m, nil
	case "up", "ctrl+p":
		m.cur[paneModel] = max(0, m.cur[paneModel]-1)
		return m, nil
	case "down", "ctrl+n":
		m.cur[paneModel] = min(max(0, len(m.found)-1), m.cur[paneModel]+1)
		return m, nil
	}
	var cmd tea.Cmd
	m.find, cmd = m.find.Update(msg)
	m.cur[paneModel] = 0
	m.refind()
	return m, cmd
}

// ---- adding a provider -----------------------------------------------------

// firstPresets are the vendors ixio offers first.
var firstPresets = []string{"aisa", "trustedrouter", "openrouter"}

func (m launcherModel) startAdd() launcherModel {
	if m.presets == nil {
		all := provider.Presets()
		for i := len(firstPresets) - 1; i >= 0; i-- {
			if j := slices.IndexFunc(all, func(p provider.PresetDef) bool { return p.ID == firstPresets[i] }); j > 0 {
				all = append([]provider.PresetDef{all[j]}, slices.Delete(slices.Clone(all), j, j+1)...)
			}
		}
		m.presets = all
	}
	m.mode = launchAddWho
	m.who = newInput("a provider: aisa, trustedrouter, openrouter, …")
	m.whoCur = 0
	m.refilterWho()
	return m
}

func (m *launcherModel) refilterWho() {
	q := strings.ToLower(strings.TrimSpace(m.who.Value()))
	m.whoList = m.whoList[:0]
	for _, p := range m.presets {
		if q == "" || strings.Contains(strings.ToLower(p.ID+" "+p.Name), q) {
			m.whoList = append(m.whoList, p)
		}
	}
	m.whoCur = clamp(m.whoCur, len(m.whoList))
}

func (m launcherModel) addWhoKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.mode = launchPick
		return m, nil
	case "up", "ctrl+p":
		m.whoCur = max(0, m.whoCur-1)
		return m, nil
	case "down", "ctrl+n":
		m.whoCur = min(max(0, len(m.whoList)-1), m.whoCur+1)
		return m, nil
	case "enter":
		if len(m.whoList) == 0 {
			return m, nil
		}
		d := m.whoList[clamp(m.whoCur, len(m.whoList))]
		p, err := provider.FromPreset(d.ID)
		if err != nil {
			m.mode = launchPick
			m.say(err.Error(), false)
			return m, nil
		}
		// a vendor asked for more than a key (Google Cloud's project, an
		// address of one's own) is added on the settings pages
		if pr := provider.Preset(d.ID); p.IsVertex() || pr != nil && (pr.Endpoint != "" || pr.Kind == provider.KindLocal) {
			m.mode = launchPick
			m.say(d.Name+" needs more than a key: add it with `ixio provider add "+d.ID+" …` or on the settings pages (s)", false)
			return m, nil
		}
		m.adding, m.mode = p, launchAddKey
		m.key = newInput("the API key")
		m.key.EchoMode = textinput.EchoPassword
		m.key.EchoCharacter = '•'
		return m, nil
	}
	var cmd tea.Cmd
	m.who, cmd = m.who.Update(msg)
	m.whoCur = 0
	m.refilterWho()
	return m, cmd
}

func (m launcherModel) addKeyKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.mode = launchPick
		return m, nil
	case "enter":
		p := m.adding
		p.Key = strings.TrimSpace(m.key.Value())
		if p.Key == "" {
			if pr := provider.Preset(p.Preset); pr == nil || !pr.NoKey {
				return m, nil
			}
		}
		m.mode = launchPick
		m.say("adding "+p.Name+"…", true)
		return m, addCmd(p)
	}
	var cmd tea.Cmd
	m.key, cmd = m.key.Update(msg)
	return m, cmd
}

// ---- view ------------------------------------------------------------------

var (
	sPaneOn  = lipgloss.NewStyle().Bold(true).Foreground(cAccent)
	sPaneOff = lipgloss.NewStyle().Bold(true).Foreground(cMuted)
)

func (m launcherModel) View() string {
	w := max(m.w, 60)
	var b strings.Builder
	b.WriteString("\n" + pad + sTitle.Render("◉ ixio") + sMuted.Render("   start an agent on any model, in a sandbox") + "\n\n")

	switch m.mode {
	case launchAddWho:
		b.WriteString(m.addWhoView(w))
	case launchAddKey:
		b.WriteString(m.addKeyView())
	default:
		b.WriteString(m.panesView(w))
	}
	if m.mode == launchPick || m.mode == launchFind {
		b.WriteString("\n" + m.statusView(w) + "\n")
	}
	b.WriteString("\n" + pad + m.hintsView() + "\n")
	return b.String()
}

// widths are the three panes', Agent, Model, Sandbox.
func widths(w int) (a, md, s int) {
	avail := w - 2*len(pad) - 2*3
	a = 15
	s = min(46, avail*2/5)
	md = avail - a - s
	return a, md, s
}

// paneRow is one row of a pane: its words, a lighter second part, and
// whether it is drawn dim (a choice that can't be taken).
type paneRow struct {
	main, sub string
	dim       bool
}

func (m launcherModel) panesView(w int) string {
	aw, mw, sw := widths(w)
	rows := max(m.h-12, 5)

	agentRows := make([]paneRow, len(m.agents))
	for i, a := range m.agents {
		agentRows[i] = paneRow{main: a.Name}
	}
	var modelRows []paneRow
	models := m.models
	if m.mode == launchFind {
		models = m.found
	}
	for _, r := range models {
		modelRows = append(modelRows, m.modelRow(r))
	}
	sbRows := make([]paneRow, len(m.sandboxes))
	for i, s := range m.sandboxes {
		sbRows[i] = paneRow{main: s.Name, dim: !s.Ready}
		switch {
		case !s.Ready && s.Setup != "":
			sbRows[i].sub = "— not set up yet"
		case !s.Ready:
			sbRows[i].sub = "— " + s.Needs
		}
	}

	a := m.pane("Agent", agentRows, m.cur[paneAgent], m.focus == paneAgent, aw, rows, installNote(m.agents))
	md := m.pane("Model", modelRows, m.cur[paneModel], m.focus == paneModel, mw, rows, m.modelEmpty())
	s := m.pane("Sandbox", sbRows, m.cur[paneSandbox], m.focus == paneSandbox, sw, rows, "")
	gap := "   "
	body := lipgloss.JoinHorizontal(lipgloss.Top, pad+a, gap, md, gap, s)
	if m.mode == launchFind {
		body = pad + sKey.Render("/ ") + m.find.View() + "\n\n" + body
	}
	return body + "\n"
}

func installNote(agents []launcher.AgentRow) string {
	if len(agents) > 0 {
		return ""
	}
	return "No agent is installed here.\n\n" + strings.Join(launcher.InstallHints(), "\n")
}

func (m launcherModel) modelEmpty() string {
	if m.mode == launchFind {
		return "No model has those words."
	}
	if m.agent() == nil {
		return ""
	}
	return "No model yet.\n\nPress a to add a provider."
}

func (m launcherModel) modelRow(r launcher.ModelRow) paneRow {
	row := paneRow{main: r.Label, sub: r.ProviderName}
	if !r.Added {
		row.main = "+ " + r.Label
	}
	if m.sandbox().Remote && r.Account {
		row.dim, row.sub = true, "sign-in: this computer only"
	}
	return row
}

// pane draws one pane: its title, its rows with the cursor row marked, and
// empty when it has none.
func (m launcherModel) pane(title string, rows []paneRow, cursor int, focused bool, width, height int, empty string) string {
	ts := sPaneOff
	if focused {
		ts = sPaneOn
	}
	lines := []string{ts.Render(title), sFaint.Render(strings.Repeat("─", width))}
	if len(rows) == 0 {
		for _, l := range strings.Split(empty, "\n") {
			lines = append(lines, sMuted.Render(trunc(l, width)))
		}
	}
	cursor = clamp(cursor, len(rows))
	top := 0
	if len(rows) > height {
		top = min(max(cursor-height/2, 0), len(rows)-height)
	}
	for i := top; i < len(rows) && i < top+height; i++ {
		mark, main := "  ", sText
		switch {
		case rows[i].dim:
			main = sFaint
		case i == cursor && focused:
			main = sNameOn
		}
		switch {
		case i == cursor && focused:
			mark = sCursor.Render("▸ ")
		case i == cursor:
			mark = sMuted.Render("● ")
		}
		text := main.Render(rows[i].main)
		if rows[i].sub != "" {
			text += sFaint.Render("  " + rows[i].sub)
		}
		lines = append(lines, mark+lipgloss.NewStyle().MaxWidth(width-2).Render(text))
	}
	if len(rows) > height {
		lines = append(lines, sFaint.Render(fmt.Sprintf("%d of %d", cursor+1, len(rows))))
	}
	return lipgloss.NewStyle().Width(width).Render(strings.Join(lines, "\n"))
}

// statusView is what Enter would do, or why it can't, and one line on the
// sandbox under the cursor.
func (m launcherModel) statusView(w int) string {
	var line string
	switch {
	case m.flash != "":
		st := sBad
		if m.flashOK {
			st = sOK
		}
		line = st.Render(m.flash)
	case m.agent() == nil:
		line = sBad.Render("No agent is installed here yet.")
	case m.model() == nil:
		line = sBad.Render("No model yet: press a to add a provider.")
	default:
		a, r, sb := m.agent(), m.model(), m.sandbox()
		c := launcher.Choice{Agent: a.ID, Sandbox: sb.ID}
		line = sKey.Render("Enter ") + sNameOn.Render("starts "+c.Describe(r.Label))
		if !r.Added {
			line += sMuted.Render("  (adds it to " + r.ProviderName + "'s models)")
		}
		switch {
		case !sb.Ready && sb.Setup != "":
			line = sKey.Render("Enter ") + sNameOn.Render("sets up "+sb.Name+": "+sb.Setup)
		case !sb.Ready:
			line = sBad.Render(sb.Name + " isn't ready: " + sb.Needs)
		}
	}
	note := sMuted.Render(m.sandbox().Note)
	return pad + lipgloss.NewStyle().MaxWidth(w-2).Render(line) + "\n" + pad + lipgloss.NewStyle().MaxWidth(w-2).Render(note)
}

func (m launcherModel) hintsView() string {
	var kv []string
	switch m.mode {
	case launchFind:
		kv = []string{"↵", "pick", "↑↓", "choose", "esc", "back"}
	case launchAddWho:
		kv = []string{"↵", "pick", "↑↓", "choose", "esc", "back"}
	case launchAddKey:
		kv = []string{"↵", "add", "esc", "back"}
	default:
		kv = []string{"↵", "start", "←→", "pane", "↑↓", "choose", "/", "find a model", "a", "add a provider", "s", "settings", "q", "quit"}
	}
	var parts []string
	for i := 0; i+1 < len(kv); i += 2 {
		parts = append(parts, sKey.Render(kv[i])+" "+sMuted.Render(kv[i+1]))
	}
	return strings.Join(parts, sFaint.Render("  ·  "))
}

func (m launcherModel) addWhoView(w int) string {
	var b strings.Builder
	b.WriteString(pad + sPaneOn.Render("Add a provider") + "\n" + pad + sFaint.Render(strings.Repeat("─", min(w-4, 60))) + "\n")
	b.WriteString(pad + sKey.Render("/ ") + m.who.View() + "\n\n")
	rows := max(m.h-14, 5)
	top := 0
	if len(m.whoList) > rows {
		top = min(max(m.whoCur-rows/2, 0), len(m.whoList)-rows)
	}
	for i := top; i < len(m.whoList) && i < top+rows; i++ {
		p := m.whoList[i]
		mark, name := "  ", sText.Render(p.Name)
		if i == m.whoCur {
			mark, name = sCursor.Render("▸ "), sNameOn.Render(p.Name)
		}
		b.WriteString(pad + mark + name + sFaint.Render("  "+p.ID) + "\n")
	}
	return b.String()
}

func (m launcherModel) addKeyView() string {
	var b strings.Builder
	b.WriteString(pad + sPaneOn.Render("Add "+m.adding.Name) + "\n\n")
	b.WriteString(pad + sKey.Render("key  ") + m.key.View() + "\n\n")
	hint := "the key is kept in ixio's providers file, on this computer"
	if m.adding.KeysURL != "" {
		hint = "keys: " + m.adding.KeysURL
	}
	b.WriteString(pad + sMuted.Render(hint) + "\n")
	return b.String()
}
