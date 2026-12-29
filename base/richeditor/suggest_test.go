package richeditor_test

import (
	"testing"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/base/richeditor"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestSuggestDocumentMatchAndReset(t *testing.T) {
	var s *core.Suggest
	var from, to, accepts int
	var inserted string
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		s = core.NewSuggest(cx, core.SuggestOptions{OnAccept: func(a, b int, text string) {
			from, to, inserted = a, b, text
			accepts++
		}})
		return core.View{}
	})
	app.Post(func() {
		s.SetFocused(true)
		s.SetMatch("::", "al", 30, 34)
		s.Accept("alice")
		s.Accept("bob")
		s.SetMatch("::", "alice", 30, 37)
	})
	app.Settle()
	if s.Open() || accepts != 1 || from != 30 || to != 34 || inserted != "alice" {
		t.Fatalf("open=%v, accepted [%d,%d) %q x%d", s.Open(), from, to, inserted, accepts)
	}
	app.Post(func() {
		s.Reset()
		s.SetMatch("::", "al", 30, 34)
	})
	app.Settle()
	if !s.Open() || s.Trigger() != "::" || s.Query() != "al" {
		t.Fatal("same match stayed dismissed in a new document")
	}
	app.Post(s.ClearMatch)
	app.Settle()
	if s.Open() {
		t.Fatal("cleared match stayed open")
	}
}

func TestViewSuggestCycleAndAsyncItems(t *testing.T) {
	s := session(t, "")
	var ref richeditor.Ref
	var suggest *core.Suggest
	var reordered *core.Signal[bool]
	var accepts, from, to int
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		reordered = core.NewSignal(cx, false)
		suggest = core.NewSuggest(cx, core.SuggestOptions{OnAccept: func(a, b int, text string) {
			accepts++
			from, to = a, b
			s.RunNamed("insertMention", richeditor.Attrs{"id": text})
		}})
		return column(320, 200,
			richeditor.View{Editor: s, Ref: &ref, Suggest: &richeditor.SuggestBinding{Suggest: suggest, Keys: []string{"mention"}}},
			base.SuggestList{Suggest: suggest, TestID: "people", TabBehavior: base.SuggestTabCycle,
				PopupStyle: core.Style{Width: core.Pt(200)}, ItemStyle: core.Style{Height: core.Pt(25)},
				ItemKey:    func(item base.SuggestItem) string { return item.ID },
				TrackItems: true,
				Items: func(string) []base.SuggestItem {
					alice := base.SuggestItem{ID: "a", Label: "alice"}
					bob := base.SuggestItem{ID: "b", Label: "bob"}
					if reordered.Get() {
						return []base.SuggestItem{alice, bob, {ID: "c", Label: "carol"}}
					}
					return []base.SuggestItem{alice, {ID: "off", Label: "away", Disabled: true}, bob}
				}})
	}, desktop())
	const field = "role:textbox"
	app.Type(field, "@a")
	check := func(label string) {
		t.Helper()
		active := app.ActiveDescendant(field)
		if active == nil || active.ID != app.Find("role:option "+label).ID || len(app.Controls(field)) != 1 {
			t.Fatalf("want active option %s in controlled list", label)
		}
	}
	check("alice")
	if anchor := suggest.Anchor(); anchor.Size.Height == 0 || anchor != ref.PageBounds(1) {
		t.Fatalf("anchor %v, want trigger at %v", anchor, ref.PageBounds(1))
	}
	app.Key("shift+tab")
	check("bob")
	app.Key("tab")
	check("alice")
	app.TextCommand(field, "moveDown:")
	check("bob")
	app.Post(func() { reordered.Set(true) })
	app.Settle()
	check("bob")
	app.Key("shift+enter")
	if accepts != 0 || s.Text() != "@a" || !app.Exists("id:people") {
		t.Fatalf("Shift+Enter accepted %d times or edited %q", accepts, s.Text())
	}
	app.Compose(field, "x")
	app.Settle()
	if !suggest.Composing() || suggest.HandleKey("enter") {
		t.Fatal("list took a composing input method's Return")
	}
	app.Compose(field, "")
	app.Settle()
	app.Key("down")
	check("carol")
	app.Key("up")
	check("bob")
	before := s.State().Revision
	app.Submit(field)
	if accepts != 1 || from != 1 || to != 3 || s.State().Revision != before+1 {
		t.Fatalf("accepted [%d,%d) x%d, revision %d -> %d", from, to, accepts, before, s.State().Revision)
	}
	if n := s.State().Doc.NodeAt(1); n == nil || n.Type.Name != "mention" || n.AttrStr("id") != "bob" || docEnd(s) != 3 {
		t.Fatalf("wanted only a mention and a space, got %s", s.JSON())
	}
	if app.Exists("id:people") || app.ActiveDescendant(field) != nil || len(app.Controls(field)) != 0 {
		t.Fatal("popup or accessible references remained after acceptance")
	}
	app.Type(field, "@")
	app.Key("enter")
	if accepts != 2 || s.State().Doc.ChildCount() != 1 || app.Exists("id:people") {
		t.Fatalf("hardware Enter accepted %d times: %s", accepts, s.JSON())
	}
}

func TestViewSuggestDismissAndSwap(t *testing.T) {
	first, err := richeditor.NewSession(richeditor.SessionConfig{
		Extensions: append(richeditor.StarterKit(richeditor.StarterOptions{}), richeditor.Mention(richeditor.MentionOptions{})),
		Plugins: []*richeditor.Plugin{richeditor.Suggestion(richeditor.SuggestionOptions{
			Key: "tag", Char: "#", AllowSpaces: true,
		})},
	})
	if err != nil {
		t.Fatal(err)
	}
	second := session(t, "")
	first.TypeText("#t @a", nil)
	second.TypeText("#t @a", nil)
	var current *core.Signal[*richeditor.Session]
	var suggest *core.Suggest
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		current = core.NewSignal(cx, first)
		suggest = core.NewSuggest(cx, core.SuggestOptions{})
		return column(300, 200,
			richeditor.View{EditorFunc: current.Get, Suggest: &richeditor.SuggestBinding{Suggest: suggest, Keys: []string{"tag", "mention"}}},
			base.SuggestList{Suggest: suggest, TestID: "popup", PopupStyle: core.Style{Width: core.Pt(150)},
				Items: func(string) []base.SuggestItem { return []base.SuggestItem{{Label: "alice"}} }})
	}, phone(t, core.OSAndroid))
	app.Focus("role:textbox")
	if !app.Exists("id:popup") || suggest.Trigger() != "@" || suggest.Query() != "a" {
		t.Fatalf("nearest trigger: %q %q", suggest.Trigger(), suggest.Query())
	}
	app.Back()
	if app.Exists("id:popup") || richeditor.SuggestionStateOf(first.State(), "mention").Active || richeditor.SuggestionStateOf(first.State(), "tag").Active {
		t.Fatal("Back did not dismiss overlapping suggestions")
	}
	app.Type("role:textbox", "l")
	if app.Exists("id:popup") {
		t.Fatal("dismissed trigger reopened on typing")
	}
	app.Post(func() { current.Set(second) })
	app.Settle()
	if !app.Exists("id:popup") || !app.Find("role:textbox").Focused || suggest.Query() != "a" {
		t.Fatal("same trigger on another session did not open with focus preserved")
	}
	app.Key("escape")
	if app.Exists("id:popup") || richeditor.SuggestionStateOf(second.State(), "mention").Active {
		t.Fatal("Escape did not dismiss the new session's match")
	}
}

func TestSharedSuggestFollowsTheViewWithFocus(t *testing.T) {
	older, newer := session(t, ""), session(t, "")
	older.TypeText("@a", nil)
	newer.TypeText("@b", nil)
	var showOlder, showNewer *core.Signal[bool]
	var suggest *core.Suggest
	editor := func(id string, s *richeditor.Session) func(*core.Scope) core.Node {
		return func(*core.Scope) core.Node {
			return sized(s, id, core.Style{}, func(v *richeditor.View) {
				v.Suggest = &richeditor.SuggestBinding{Suggest: suggest}
			})
		}
	}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		showOlder, showNewer = core.NewSignal(cx, true), core.NewSignal(cx, false)
		suggest = core.NewSuggest(cx, core.SuggestOptions{})
		return column(300, 200,
			core.Show{When: showOlder.Get, Then: editor("older", older)},
			core.Show{When: showNewer.Get, Then: editor("newer", newer)})
	}, desktop())
	check := func(when, query string) {
		t.Helper()
		app.Settle()
		if !suggest.Open() || suggest.Query() != query {
			t.Fatalf("%s: open=%v, query %q, want %q open", when, suggest.Open(), suggest.Query(), query)
		}
	}
	app.Focus("id:older >> role:textbox")
	check("older focused", "a")
	app.Post(func() { showNewer.Set(true) })
	check("newer mounted without focus", "a")
	app.Focus("id:newer >> role:textbox")
	check("newer focused", "b")
	app.Post(func() { showOlder.Set(false) })
	check("older unmounted", "b")
	app.Post(func() { showNewer.Set(false) })
	app.Settle()
	if suggest.Open() || suggest.Query() != "" {
		t.Fatalf("the last view left open=%v, query %q", suggest.Open(), suggest.Query())
	}
}

// swapEditor is an editor on first, and what swaps its session.
func swapEditor(t *testing.T, first *richeditor.Session) (*nsgotest.App, func(*richeditor.Session)) {
	t.Helper()
	var current *core.Signal[*richeditor.Session]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		current = core.NewSignal(cx, first)
		return sized(nil, "rich", core.Style{Width: core.Pt(300), Height: core.Pt(200)}, func(v *richeditor.View) { v.EditorFunc = current.Get })
	}, desktop())
	app.Settle()
	return app, func(s *richeditor.Session) {
		app.Post(func() { current.Set(s) })
		app.Settle()
	}
}

func TestSessionSwapRebindsKeysWhileFocused(t *testing.T) {
	pressed := map[string]int{}
	keyed := func(name, key string) *richeditor.Session {
		s, err := richeditor.NewSession(richeditor.SessionConfig{
			Extensions: richeditor.StarterKit(richeditor.StarterOptions{}),
			Plugins: []*richeditor.Plugin{richeditor.Keymap("test", map[string]richeditor.Command{
				key: func(*richeditor.State, func(*richeditor.Transaction)) bool { pressed[name]++; return true },
			})},
		})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	first, second := keyed("first", "Mod-j"), keyed("second", "Mod-l")
	app, swap := swapEditor(t, first)
	app.Focus("role:textbox")
	check := func(when string, wantFirst, wantSecond int) {
		t.Helper()
		app.Key("mod+j")
		app.Key("mod+l")
		if pressed["first"] != wantFirst || pressed["second"] != wantSecond {
			t.Fatalf("%s: commands ran %v, want first %d, second %d", when, pressed, wantFirst, wantSecond)
		}
	}
	check("first session", 1, 0)
	swap(second)
	if !app.Find("role:textbox").Focused {
		t.Fatal("the swap took the focus")
	}
	check("second session", 1, 1)
	swap(first)
	check("first session again", 2, 1)
}

func TestSessionSwapEndsCompositionWithoutSuggest(t *testing.T) {
	const field = "role:textbox"
	first, second := session(t, "ab"), session(t, "cd")
	st := second.State()
	second.Dispatch(st.Tr().SetSelection(richeditor.TextSelectionAt(st.Doc, docEnd(second), docEnd(second))))
	app, swap := swapEditor(t, first)
	app.Focus(field)
	app.Compose(field, "x")
	app.Settle()
	if got := app.Find(field).Composing; got != "x" {
		t.Fatalf("composing %q before the swap", got)
	}
	swap(second)
	if got := app.Find(field).Composing; got != "" {
		t.Fatalf("still composing %q after the swap", got)
	}
	if first.Text() != "ab" || second.Text() != "cd" {
		t.Fatalf("the composition reached a document: first %q, second %q", first.Text(), second.Text())
	}
	app.Type(field, "z")
	app.Settle()
	if first.Text() != "ab" || second.Text() != "cdz" {
		t.Fatalf("typing after the swap: first %q, second %q", first.Text(), second.Text())
	}
}

func TestMarkAttributesAcrossSelectionAndStoredMarks(t *testing.T) {
	s := session(t, "plain [link](https://example.org) text")
	st := s.State()
	s.Dispatch(st.Tr().SetSelection(richeditor.TextSelectionAt(st.Doc, 1, docEnd(s))))
	attrs := s.MarkAttributes("link")
	if attrs["href"] != "https://example.org" || s.MarkAttributes("unknown") != nil {
		t.Fatalf("selection attributes %v", attrs)
	}
	attrs["href"] = "changed"
	if s.MarkAttributes("link")["href"] == "changed" {
		t.Fatal("reading attributes exposed the document's map")
	}
	st = s.State()
	stored := st.Schema.Marks["link"].Create(richeditor.Attrs{"href": "https://example.net"})
	s.Dispatch(st.Tr().SetSelection(richeditor.TextSelectionAt(st.Doc, 1, 1)).SetStoredMarks([]*richeditor.Mark{stored}))
	if got := richeditor.MarkAttributes(s.State(), "link")["href"]; got != "https://example.net" {
		t.Fatalf("stored link %v", got)
	}
}
