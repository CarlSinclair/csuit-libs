package selfmonitor

import "sync"

var (
	gaugeMu sync.Mutex
	gauges  = map[string]float64{}
)

func Incr(name string) { Add(name, 1) }

func Add(name string, delta float64) {
	gaugeMu.Lock()
	gauges[name] += delta
	gaugeMu.Unlock()
}

func Set(name string, v float64) {
	gaugeMu.Lock()
	gauges[name] = v
	gaugeMu.Unlock()
}

func gaugeSnapshot() map[string]float64 {
	gaugeMu.Lock()
	defer gaugeMu.Unlock()
	if len(gauges) == 0 {
		return nil
	}
	out := make(map[string]float64, len(gauges))
	for k, v := range gauges {
		out[k] = v
	}
	return out
}
