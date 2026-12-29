package base

import (
	"strconv"

	"github.com/nsgo-dev/nsgo/base/internal/parts"
	"github.com/nsgo-dev/nsgo/core"
)

// SuggestItem is a row of a SuggestList, which shows the rows in the app's order and filters none.
type SuggestItem struct {
	ID, Label, Detail string
	// Insert replaces the trigger and the query as the row is accepted; Label does when it is empty.
	Insert   string
	Disabled bool
}

// Text is what accepting the row inserts unless the list's OnAccept says otherwise: Insert, or Label when Insert is empty.
func (it SuggestItem) Text() string {
	if it.Insert != "" {
		return it.Insert
	}
	return it.Label
}

// SuggestTabBehavior chooses what Tab does in a suggestion list.
type SuggestTabBehavior uint8

const (
	SuggestTabAccept SuggestTabBehavior = iota
	SuggestTabCycle
)

// SuggestList shows the rows Items returns for a core.Suggest's query in an overlay at the caret, beside the field the Suggest follows, while the query is open and has rows, on the list Select and Combobox open. While it shows and no input method composes in the field, Up and Down move the highlight over the enabled rows and around the ends, Page Up and Page Down by a page, stopping at the ends, Return and (by default) Tab accept the highlighted row and Escape closes the query; the field keeps its own keys otherwise. A press accepts a row, on a desktop as the button goes down. The rows take no focus and a tap on them keeps the software keyboard up, so the field keeps the focus, and a highlight the keys move is announced while a screen reader runs. Give the field the combobox role, with Expanded following OnOpen and OnClose. It has no look.
type SuggestList struct {
	Suggest *core.Suggest
	// Items returns the rows for a query. It runs untracked on the engine goroutine, once per query and trigger while the query is open; an app may memoize it, and reads which trigger opened the query with Suggest.Trigger.
	Items func(query string) []SuggestItem
	// ItemsFunc replaces Items and tracks its reads, such as asynchronous results.
	ItemsFunc func(query string) []SuggestItem
	// ItemKey gives each row a stable identity across updates to one query.
	ItemKey func(SuggestItem) string
	// SuggestTabCycle moves the highlight on Tab and Shift+Tab. Enter accepts
	// and Shift+Enter stays in the list without accepting.
	TabBehavior SuggestTabBehavior
	// OnAccept hears an enabled row accepted, by a key or a press, and returns the text that replaces the trigger and the query, "" to remove them, such as for a row that attaches an item or runs a command instead; item.Text() is what is inserted when OnAccept is nil.
	OnAccept func(item SuggestItem, index int) string
	// Several keeps the list open on its query for a row that is accepted while the platform's command key is down, Command on Apple systems and Control elsewhere, by Return or a press: what the row inserts goes before the trigger, and more rows can follow. It has no effect where core.SuggestOptions.OnAccept replaces the edit.
	Several bool

	// Placement, Align, Offset and Margin place the overlay beside the caret, as core.Overlay's.
	Placement      core.Placement
	Align          core.Align
	Offset, Margin core.Points

	PopupClass     string
	PopupStyle     core.Style
	PopupStyleFunc func() core.Style
	ListClass      string
	ListStyle      core.Style
	ItemClass      string
	ItemStyle      core.Style
	// ItemStyleFunc is each row's style following what it reads: the highlighted row's Focused state among them.
	ItemStyleFunc func() core.Style
	// RenderItem draws row index of what Items returned, a text of its Label when nil.
	RenderItem func(item SuggestItem, index int) core.Node

	// OnOpen and OnClose hear the rows show and go.
	OnOpen, OnClose func()
	// Label names the rows' list for screen readers, apart from the field; LabelFunc replaces it and may change, such as with the trigger.
	Label     string
	LabelFunc func() string
	TestID    string
}

var suggestIndexStrings = func() [1024]string {
	var out [1024]string
	for i := range out {
		out[i] = strconv.Itoa(i)
	}
	return out
}()

func suggestIndexValue(i int) string {
	if i >= 0 && i < len(suggestIndexStrings) {
		return suggestIndexStrings[i]
	}
	return strconv.Itoa(i)
}

// Render implements core.Node.
func (l SuggestList) Render(cx *core.Scope) core.Node {
	s := l.Suggest
	if s == nil {
		return core.Group{}
	}
	rows := core.NewMemoFunc(cx, func() []SuggestItem {
		if !s.Open() || l.Items == nil && l.ItemsFunc == nil {
			return nil
		}
		s.Trigger()
		q := s.Query()
		if l.ItemsFunc != nil {
			return l.ItemsFunc(q)
		}
		return core.Untracked(cx, func() []SuggestItem { return l.Items(q) })
	}, nil)
	// listbox follows Value through reorders. IDs need not be unique, so
	// only use an app-provided key when the app opts into that behavior.
	items := func() []SelectItem {
		r := rows.Get()
		out := make([]SelectItem, len(r))
		for i, it := range r {
			value := suggestIndexValue(i)
			if l.ItemKey != nil {
				value = l.ItemKey(it)
			}
			out[i] = SelectItem{Value: value, Title: it.Label, Disabled: it.Disabled}
		}
		return out
	}
	none := ""
	lb := newListbox(cx, items, func() bool { return true }, listQuery{controlled: func() *string { return &none }}, true)
	shown := func() bool { return s.Open() && len(rows.Get()) > 0 }
	first := func(shown *listShown, _ []SelectItem) int { return shown.step(-1, listMove{kind: moveFirst}) }
	var lastTrigger, lastQuery string
	was := false
	cx.Effect(func() {
		now := shown()
		trigger, query := s.Trigger(), s.Query()
		cx.Untrack(func() {
			switch {
			case now && !was:
				lb.opened(first)
				if l.OnOpen != nil {
					l.OnOpen()
				}
			case now:
				if l.ItemKey == nil || trigger != lastTrigger || query != lastQuery {
					lb.highlightFirst()
				}
			case was:
				lb.closed()
				if l.OnClose != nil {
					l.OnClose()
				}
			}
			was, lastTrigger, lastQuery = now, trigger, query
		})
	})
	controls := []*core.Ref{lb.listboxRef}
	cx.Effect(func() {
		if shown() {
			s.SetControls(controls)
			s.SetActiveDescendant(lb.activeDescendant())
			return
		}
		s.SetActiveDescendant(nil)
		s.SetControls(nil)
	})
	cx.Cleanup(func() {
		s.SetActiveDescendant(nil)
		s.SetControls(nil)
	})
	accept := func(item int, more bool) {
		r := rows.GetUntracked()
		if item < 0 || item >= len(r) || r[item].Disabled {
			return
		}
		text := r[item].Text()
		if l.OnAccept != nil {
			text = l.OnAccept(r[item], item)
		}
		if more {
			s.Insert(text)
			return
		}
		s.Accept(text)
	}
	// The keys are bound while the rows show, beside the field that edits, as a search field's: an input method composing keeps them.
	keys := core.Show{When: func() bool { return shown() && !s.Composing() }, Then: func(cx *core.Scope) core.Node {
		move := func(key string, by func() listMove) {
			s.BindKey(cx, key, core.KeyOptions{When: core.KeyAlways, Repeat: true}, func() { lb.moveBy(by()) })
		}
		fixed := func(kind moveKind) func() listMove { return func() listMove { return listMove{kind: kind} } }
		move("up", fixed(movePrevious))
		move("down", fixed(moveNext))
		move("pageup", func() listMove { return listMove{movePageUp, lb.page()} })
		move("pagedown", func() listMove { return listMove{movePageDown, lb.page()} })
		s.BindKey(cx, "escape", core.KeyOptions{When: core.KeyAlways}, s.Close)
		if l.TabBehavior == SuggestTabCycle {
			move("tab", fixed(moveNext))
			move("shift+tab", fixed(movePrevious))
			s.BindKey(cx, "shift+enter", core.KeyOptions{When: core.KeyAlways}, func() {})
		}
		// Leave acceptance keys to the field when no row is enabled.
		return core.Show{When: func() bool { return lb.highlight.Get() >= 0 }, Then: func(cx *core.Scope) core.Node {
			acceptHighlighted := func() { accept(lb.highlight.GetUntracked(), false) }
			s.BindKey(cx, "enter", core.KeyOptions{When: core.KeyAlways}, acceptHighlighted)
			if l.TabBehavior != SuggestTabCycle {
				s.BindKey(cx, "tab", core.KeyOptions{When: core.KeyAlways}, acceptHighlighted)
			}
			if l.Several {
				s.BindKey(cx, "mod+enter", core.KeyOptions{When: core.KeyAlways}, func() { accept(lb.highlight.GetUntracked(), true) })
			}
			return nil
		}}
	}}
	list := listParts{list: part{Class: l.ListClass, Style: l.ListStyle}, item: parts.Of(l.ItemClass, l.ItemStyle, l.ItemStyleFunc),
		listLabel: l.Label, listLabelFunc: l.LabelFunc, keyboardTaps: core.KeyboardTapsHandled}
	if l.RenderItem != nil {
		list.renderItem = func(e SelectEntry) core.Node {
			if r := rows.Get(); e.Index < len(r) {
				return l.RenderItem(r[e.Index], e.Index)
			}
			return nil
		}
	}
	held := func(m core.Modifiers) bool {
		if core.Untracked(cx, cx.Env().AppleKeys) {
			return m.Platform
		}
		return m.Control
	}
	hooks := listHooks{open: shown, choose: func(item int) { accept(item, false) }, press: func(item int, e core.PressEvent) { accept(item, l.Several && held(e.Modifiers)) }, selected: func(string) bool { return false }}
	return core.Group{keys, core.Show{When: shown, Then: func(cx *core.Scope) core.Node {
		leaveBar(cx)
		return core.Overlay{AnchorBounds: s.Anchor, OnCancel: s.Close, Placement: l.Placement, Align: l.Align, Offset: l.Offset, Margin: l.Margin, HoldToRoom: true,
			Class: l.PopupClass, Style: l.PopupStyle, StyleFunc: l.PopupStyleFunc, TestID: l.TestID, Children: lb.content(false, false, list, hooks)}
	}}}
}
