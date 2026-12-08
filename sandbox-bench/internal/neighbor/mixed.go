package neighbor

type WorkerConfig struct {
	Kind       string             `json:"kind"`
	Parameters map[string]float64 `json:"parameters"`
}
