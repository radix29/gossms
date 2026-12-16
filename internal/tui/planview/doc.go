// Package planview is a reusable TUI control that renders a parsed SQL
// Server execution plan (internal/showplan.Plan) as a tabbed view: a
// graphical operator plan, an expandable tree, the raw plan XML, and a
// current-statement operator Summary. Plan and Tree share right-hand Properties.
// A native tuikit TabGroup hosts the shared operator child, XML editor and
// Summary grid; PlanView retains plan data, operator identity and live policy.
//
// PlanView knows nothing about gossms' App: like every tuikit control it talks
// outward only through callbacks and getters, so it embeds in a query panel or
// a standalone panel.
package planview
