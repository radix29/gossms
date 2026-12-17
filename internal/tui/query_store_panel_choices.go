package tui

import (
	"slices"
	"strconv"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/tuikit/containers"
)

type qsChoices struct {
	report     containers.ChoiceSelector[string]
	metric     containers.ChoiceSelector[gosmo.QSMetric]
	statistic  containers.ChoiceSelector[gosmo.QSStatistic]
	window     containers.ChoiceSelector[qsWindow]
	top        containers.ChoiceSelector[int]
	minimum    containers.ChoiceSelector[int64]
	regression containers.ChoiceSelector[float64]
}

func (c *qsChoices) invalidate() {
	c.report.Invalidate()
	c.metric.Invalidate()
	c.statistic.Invalidate()
	c.window.Invalidate()
	c.top.Invalidate()
	c.minimum.Invalidate()
	c.regression.Invalidate()
}

func (p *QueryStorePanel) bindChoices() {
	source := func() any {
		return struct {
			connection any
			database   string
			report     int
			drill      *qsDrill
		}{p.conn, p.dbName, p.reportIdx, p.drill}
	}
	p.choices.report.SetConfig(containers.ChoiceConfig[string]{
		Values:  func() []string { return queryStoreReportTitles },
		Current: func() (string, bool) { return p.report().Title, true },
		Label:   func(title string) string { return title },
		Text:    func(string, bool) string { return p.viewTitle() },
		Enabled: func(string) bool { return !p.selDisabled(qsToolReport) },
		Reason:  func(string) string { return p.selReason(qsToolReport) },
		Choose:  p.ShowReport,
		Prefix:  "Report:", Context: source,
	})
	p.choices.metric.SetConfig(containers.ChoiceConfig[gosmo.QSMetric]{
		Values:  p.availableMetrics,
		Current: func() (gosmo.QSMetric, bool) { return p.metric, true },
		Label:   func(metric gosmo.QSMetric) string { return string(metric) },
		Enabled: func(gosmo.QSMetric) bool { return !p.selDisabled(qsToolMetric) },
		Reason:  func(gosmo.QSMetric) string { return p.selReason(qsToolMetric) },
		Choose:  func(metric gosmo.QSMetric) { p.metric = metric; p.Load() },
		Prefix:  "Metric:", Context: source,
	})
	p.choices.statistic.SetConfig(containers.ChoiceConfig[gosmo.QSStatistic]{
		Values:  gosmo.QSStatistics,
		Current: func() (gosmo.QSStatistic, bool) { return p.stat, true },
		Label:   func(stat gosmo.QSStatistic) string { return string(stat) },
		Enabled: func(stat gosmo.QSStatistic) bool {
			return !p.selDisabled(qsToolStatistic) && (p.drill == nil || qsStatValidForDrill(stat, *p.drill))
		},
		Reason: func(gosmo.QSStatistic) string {
			if p.selDisabled(qsToolStatistic) {
				return p.selReason(qsToolStatistic)
			}
			return "per category only"
		},
		Choose: func(stat gosmo.QSStatistic) { p.stat, p.statChosen = stat, true; p.Load() },
		Prefix: "Statistic:", Context: source,
	})
	p.choices.window.SetConfig(containers.ChoiceConfig[qsWindow]{
		Values:  func() []qsWindow { return qsWindows },
		Current: func() (qsWindow, bool) { return qsWindows[p.windowIdx], true },
		Label:   func(window qsWindow) string { return window.label },
		Enabled: func(qsWindow) bool { return !p.selDisabled(qsToolWindow) },
		Reason:  func(qsWindow) string { return p.selReason(qsToolWindow) },
		Choose:  func(window qsWindow) { p.windowIdx = slices.Index(qsWindows, window); p.Load() },
		Prefix:  "Window:", Context: source,
	})
	p.choices.top.SetConfig(containers.ChoiceConfig[int]{
		Values:  func() []int { return qsTopCounts },
		Current: func() (int, bool) { return qsTopCounts[p.topIdx], true },
		Label:   strconv.Itoa,
		Enabled: func(int) bool { return !p.selDisabled(qsToolTop) },
		Reason:  func(int) string { return p.selReason(qsToolTop) },
		Choose:  func(count int) { p.topIdx = slices.Index(qsTopCounts, count); p.Load() },
		Prefix:  "Top:", Context: source,
	})
	p.choices.minimum.SetConfig(containers.ChoiceConfig[int64]{
		Values:  func() []int64 { return qsMinExecCounts },
		Current: func() (int64, bool) { return qsMinExecCounts[p.minExecIdx], true },
		Label:   func(count int64) string { return qsMinExecLabel(slices.Index(qsMinExecCounts, count)) },
		Enabled: func(int64) bool { return !p.actDisabled(qsActMinExec) },
		Reason:  func(int64) string { return p.actReason(qsActMinExec) },
		Choose:  func(count int64) { p.minExecIdx = slices.Index(qsMinExecCounts, count); p.Load() },
		Prefix:  "Min execs:", Context: source,
	})
	p.choices.regression.SetConfig(containers.ChoiceConfig[float64]{
		Values:  func() []float64 { return qsRegressionPcts },
		Current: func() (float64, bool) { return qsRegressionPcts[p.regressIdx], true },
		Label:   func(percent float64) string { return qsRegressionLabel(slices.Index(qsRegressionPcts, percent)) },
		Enabled: func(float64) bool { return !p.actDisabled(qsActRegression) },
		Reason:  func(float64) string { return p.actReason(qsActRegression) },
		Choose:  func(percent float64) { p.regressIdx = slices.Index(qsRegressionPcts, percent); p.Load() },
		Prefix:  "Regression:", Context: source,
	})
}
