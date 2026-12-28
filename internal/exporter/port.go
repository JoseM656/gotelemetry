package exporter

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
)

var (
	portOnce sync.Once
	portErr  error

	payloadMu     sync.RWMutex
	latestMetrics = make(map[string]json.RawMessage)
)

type componentEnvelope struct {
	Component string `json:"component"`
}

// PortExporter guarda el último payload por componente y, en la primera
// llamada, levanta el servidor HTTP de solo lectura en logAddress.
func PortExporter(payload []byte, logAddress string) error {

	var env componentEnvelope
	if err := json.Unmarshal(payload, &env); err != nil {
		return fmt.Errorf("port exporter: decode component: %w", err)
	}
	if env.Component == "" {
		return fmt.Errorf("port exporter: missing component field")
	}

	// Copia defensiva del slice original
	buf := make([]byte, len(payload))
	copy(buf, payload)

	payloadMu.Lock()
	latestMetrics[env.Component] = json.RawMessage(buf)
	payloadMu.Unlock()

	portOnce.Do(func() {
		mux := http.NewServeMux()
		mux.HandleFunc("/api/v1/metrics", handleMetrics)

		srv := &http.Server{
			Addr:    logAddress,
			Handler: mux,
		}

		go func() {
			if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
				portErr = err
			}
		}()
	})

	return portErr
}

func handleMetrics(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	payloadMu.RLock()
	if len(latestMetrics) == 0 {
		payloadMu.RUnlock()
		http.Error(w, "no metrics available", http.StatusServiceUnavailable)
		return
	}

	// Si pasan ?component=cpu, devolvemos solo ese colector
	if comp := r.URL.Query().Get("component"); comp != "" {
		data, ok := latestMetrics[comp]
		payloadMu.RUnlock()
		if !ok {
			http.Error(w, "component not found", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
		return
	}

	out, err := json.Marshal(latestMetrics)
	payloadMu.RUnlock()
	if err != nil {
		http.Error(w, "failed to encode metrics", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(out)
}
