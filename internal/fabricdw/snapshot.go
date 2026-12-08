package fabricdw

import (
	"fmt"
	"math"
	"sort"
	"time"
)

func fabricGaps(n int) []float64 {
	v := make([]float64, n)
	for i := range v {
		v[i] = math.NaN()
	}
	return v
}

func fabricSnapshot(w FabricWindow, now time.Time, database string, pools []fabricPoolRow,
	requests []fabricRequestRow, poolErr, requestErr error) *FabricSnapshot {
	n := int(w.To.Sub(w.From) / w.Interval)
	s := &FabricSnapshot{
		Window: w, At: now, Database: database,
		Times: make([]time.Time, n), Details: make([][]FabricDetail, n),
		Remote: fabricGaps(n), Disk: fabricGaps(n), Memory: fabricGaps(n), Cache: fabricGaps(n),
		PoolError: poolErr, RequestError: requestErr,
	}
	detail := func(i int, label, value string) {
		s.Details[i] = append(s.Details[i], FabricDetail{Label: label, Value: value})
	}
	groupDetail := func(i int, group, label, value string) {
		s.Details[i] = append(s.Details[i], FabricDetail{Group: group, Label: label, Value: value})
	}
	status := func(err error, count int) string {
		if err != nil {
			return "Unavailable: " + err.Error()
		}
		if count == 0 {
			return "No data in window (not measured idle)"
		}
		return fmt.Sprintf("%d aggregate rows in window", count)
	}
	if poolErr == nil {
		s.PoolRows = len(pools)
	}
	if requestErr == nil {
		s.RequestRows = len(requests)
	}
	for i := range n {
		s.Times[i] = w.From.Add(time.Duration(i) * w.Interval)
		detail(i, "Bucket UTC", s.Times[i].Format(time.RFC3339)+" - "+s.Times[i].Add(w.Interval).Format(time.RFC3339))
		detail(i, "Pool source", status(poolErr, s.PoolRows))
		detail(i, "Request source", status(requestErr, s.RequestRows))
		detail(i, "Pool scope", "Workspace pools; includes other warehouses and SQL endpoints")
		detail(i, "Request scope", database+" (submission context, not every database touched)")
		detail(i, "History", "Completed requests; latest 15 min excluded; later arrivals possible")
		detail(i, "Pool interpretation", "Reported used vnodes / limit held until the next event; interval maxima, not live CPU")
		groupDetail(i, "CPU", "CPU interpretation", "Estimated CPU-s/s: allocated CPU spread uniformly over [start,end), clipped to bucket overlap; completed requests only, not actual host utilization")
		groupDetail(i, "IO", "Data read interpretation", "Estimated MB read during this time interval, not MB/s or an average: reported scan MB spread uniformly over execution overlap; not physical IO; COPY INTO reports zero; intermediate movement may be absent")
		groupDetail(i, "Cache", "Cache interpretation", "Memory cache hit by estimated overlap scan MB: memory / valid remote+disk+memory cohort; not request-level hit rate, RAM or result-cache hit ratio")
		detail(i, "Writes / live telemetry", "Unavailable: write throughput, live requests/blockers/waits, host CPU, allocated/resident memory")
	}
	index := func(at time.Time) int { return int(at.UTC().Sub(w.From) / w.Interval) }
	poolMap := map[string]*FabricPool{}
	addPool := func(name string) *FabricPool {
		if p := poolMap[name]; p != nil {
			return p
		}
		p := &FabricPool{Name: name}
		poolMap[name] = p
		return p
	}
	addPool("SELECT")
	addPool("NONSELECT")
	if poolErr == nil {
		for _, r := range pools {
			name := r.name.String
			if name == "" {
				name = "No pool"
			}
			p := addPool(name)
			used, available, usage := math.NaN(), math.NaN(), math.NaN()
			if r.used.Valid && r.used.Float64 >= 0 {
				used = r.used.Float64
			}
			if r.available.Valid && r.available.Float64 >= 0 {
				available = r.available.Float64
			}
			if available > 0 {
				usage = 100 * used / available
			}
			p.Times = append(p.Times, r.at.UTC())
			p.Usage, p.Used, p.Available = append(p.Usage, usage), append(p.Used, used), append(p.Available, available)
			p.CacheVnodes = append(p.CacheVnodes, r.cache.Valid && r.cache.Bool)
		}
	}
	s.Pools = append(s.Pools, *poolMap["SELECT"], *poolMap["NONSELECT"])
	var custom []string
	for name := range poolMap {
		if name != "SELECT" && name != "NONSELECT" {
			custom = append(custom, name)
		}
	}
	sort.Strings(custom)
	for _, name := range custom {
		s.Pools = append(s.Pools, *poolMap[name])
	}

	type bucketTotals struct {
		cpu, remote, disk, memory, cacheMemory, cacheTotal               float64
		count, remoteCount, diskCount, memoryCount, cpuCount, cacheCount int64
	}
	totals := make([]bucketTotals, n)
	for i := range totals {
		totals[i] = bucketTotals{cpu: math.NaN(), remote: math.NaN(), disk: math.NaN(), memory: math.NaN(), cacheMemory: math.NaN(), cacheTotal: math.NaN()}
	}
	cpu := map[string][]float64{}
	if requestErr == nil {
		for _, r := range requests {
			i, name := index(r.at), r.pool.String
			if name == "" {
				name = "No pool"
			}
			if cpu[name] == nil {
				cpu[name] = fabricGaps(n)
			}
			t := &totals[i]
			t.count += r.count
			t.remoteCount += r.remoteCount
			t.diskCount += r.diskCount
			t.memoryCount += r.memoryCount
			t.cpuCount += r.cpuCount
			t.cacheCount += r.cacheCount
			for _, pair := range []struct {
				valid bool
				value float64
				dst   *float64
			}{
				{r.cpu.Valid, r.cpu.Float64, &t.cpu}, {r.cpu.Valid, r.cpu.Float64 / (1000 * w.Interval.Seconds()), &cpu[name][i]},
				{r.remote.Valid, r.remote.Float64, &t.remote}, {r.disk.Valid, r.disk.Float64, &t.disk},
				{r.memory.Valid, r.memory.Float64, &t.memory}, {r.cacheMemory.Valid, r.cacheMemory.Float64, &t.cacheMemory},
				{r.cacheTotal.Valid, r.cacheTotal.Float64, &t.cacheTotal},
			} {
				if pair.valid {
					if math.IsNaN(*pair.dst) {
						*pair.dst = 0
					}
					*pair.dst += pair.value
				}
			}
			groupDetail(i, "CPU", name+" request coverage", fmt.Sprintf("completed %d; overlaps: CPU %d; remote %d; disk %d; memory %d; cache cohort %d",
				r.count, r.cpuCount, r.remoteCount, r.diskCount, r.memoryCount, r.cacheCount))
		}
	}
	var names []string
	for name := range cpu {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		s.CPU = append(s.CPU, FabricSeries{Name: name, Values: cpu[name]})
	}
	// A failed/empty source still has a full-length, unavailable CPU series.
	if len(s.CPU) == 0 {
		s.CPU = []FabricSeries{{Name: "No pool", Values: fabricGaps(n)}}
	}
	for i, t := range totals {
		s.Remote[i], s.Disk[i], s.Memory[i] = t.remote, t.disk, t.memory
		if t.cacheTotal > 0 {
			s.Cache[i] = 100 * t.cacheMemory / t.cacheTotal
		}
		detail(i, "Request coverage", fmt.Sprintf("completed %d; overlaps: CPU %d; remote %d; disk %d; memory %d; cache %d",
			t.count, t.cpuCount, t.remoteCount, t.diskCount, t.memoryCount, t.cacheCount))
		groupDetail(i, "CPU", "Attributed CPU ms / seconds", FormatFabricNumber(t.cpu)+" / "+FormatFabricNumber(t.cpu/1000))
		groupDetail(i, "CPU", "Estimated CPU-s/s", FormatFabricNumber(t.cpu/(1000*w.Interval.Seconds())))
		groupDetail(i, "IO", "Attributed MB remote / disk / memory", FormatFabricNumber(t.remote)+" / "+FormatFabricNumber(t.disk)+" / "+FormatFabricNumber(t.memory))
		groupDetail(i, "Cache", "Overlap cohort memory / total MB", FormatFabricNumber(t.cacheMemory)+" / "+FormatFabricNumber(t.cacheTotal))
	}
	return s
}
