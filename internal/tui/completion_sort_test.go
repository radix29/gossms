package tui

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/radix29/tuikit/controls/editor"
)

func completionSortItems(n int) []editor.CompletionItem {
	stems := []string{"Customer", "Order", "Invoice", "Product", "Ledger", "Shipment"}
	details := []string{"table", "view", "table", "table-valued function", "function"}
	items := make([]editor.CompletionItem, n)
	for i := range items {
		name := fmt.Sprintf("%s%sHistory%05d", stems[i%6], stems[i/6%6], i)
		items[i] = editor.CompletionItem{Text: name, Label: name, Detail: details[i%5], Partial: i%3 == 0}
	}
	return items
}

// Partial matches go last, then the group decides, then the label in any case;
// items equal in all three keep the order they came in.
func TestCompletionSortOrder(t *testing.T) {
	item := func(text, label, detail string, partial bool) editor.CompletionItem {
		return editor.CompletionItem{Text: text, Label: label, Detail: detail, Partial: partial}
	}
	items := []editor.CompletionItem{
		item("1", "aOrders", "table", true),
		item("2", "orders", "view", false),
		item("3", "Sales", "database", false),
		item("4", "ORDERS", "table", false),
		item("5", "Orders", "table", false),
		item("6", "zeta", "schema", false),
		item("7", "Invoices", "table", false),
		item("8", "xschema", "schema", true),
	}
	texts := func(items []editor.CompletionItem) string {
		var b strings.Builder
		for _, it := range items {
			b.WriteString(it.Text)
		}
		return b.String()
	}
	sortCompletionItems(items)
	if got, want := texts(items), "67245381"; got != want {
		t.Errorf("source order = %s, want %s", got, want)
	}

	// More ties than the sort's insertion-sort cut-off, or stability is untested.
	ties := make([]editor.CompletionItem, 500)
	for i := range ties {
		ties[i] = item(fmt.Sprint(i), []string{"Name", "NAME", "name"}[i%3], "table", i%2 == 0)
	}
	sortCompletionItems(ties)
	for i := range ties {
		want := 2*i + 1 // the odd ones are whole matches
		if i >= 250 {
			want = 2 * (i - 250)
		}
		if ties[i].Text != fmt.Sprint(want) {
			t.Fatalf("tie %d = item %s, want %d", i, ties[i].Text, want)
		}
	}

	exprs := func() []editor.CompletionItem {
		return []editor.CompletionItem{
			item("u", "dbo.abs", "function", false),
			item("f", "dbo.fn", "function", false),
			item("r", "ROW_NUMBER", "function", false),
			item("s", "SUM", "function", false),
			item("a", "ABS", "function", false),
			item("c", "id", "int", false),
			item("q", "''", "string", false),
			item("o", "zz", "outer reference", false),
			item("d", "dbo", "schema", false),
		}
	}
	// Every expression, a HAVING's and a QUALIFY's included: columns, outer
	// references, strings, UDFs, built-in scalars (a UDF named as one after
	// it), aggregates and windows, then a 2-part name's schema.
	items = exprs()
	sortCompletionItemsInContext(items, false)
	if got, want := texts(items), "coqfaursd"; got != want {
		t.Errorf("expression order = %s, want %s", got, want)
	}
}

// BenchmarkCompletionSort50k sorts what one keystroke against a 50,000-object
// catalog sorts, in name order and in no order: 42 ms and 218 ms when every
// comparison lowered both labels and ranked both items.
func BenchmarkCompletionSort50k(b *testing.B) {
	random := completionSortItems(50_000)
	rand.New(rand.NewPCG(1, 2)).Shuffle(len(random), func(i, j int) { random[i], random[j] = random[j], random[i] })
	named := slices.Clone(random)
	slices.SortFunc(named, func(a, b editor.CompletionItem) int {
		if a.Label < b.Label {
			return -1
		}
		return 1
	})
	for _, c := range []struct {
		name  string
		items []editor.CompletionItem
	}{{"named", named}, {"random", random}} {
		b.Run(c.name, func(b *testing.B) {
			b.ReportAllocs()
			items := make([]editor.CompletionItem, len(c.items))
			for b.Loop() {
				copy(items, c.items)
				sortCompletionItems(items)
			}
		})
	}
}
