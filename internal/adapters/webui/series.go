package webui

import (
	"math"
	"sort"
	"time"

	"github.com/pinedamg/orchestrAR/internal/adapters/config"
	"github.com/pinedamg/orchestrAR/internal/adapters/state"
	"github.com/pinedamg/orchestrAR/internal/core/app"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
	"github.com/pinedamg/orchestrAR/internal/core/ports"
)

const maxSeriesBuckets = 24

// TimeBucket feeds the High-DPI Canvas throughput and latency charts.
type TimeBucket struct {
	Label         string  `json:"label"`
	Allow         int     `json:"allow"`
	Interventions int     `json:"interventions"`
	P50MS         float64 `json:"p50_ms"`
	P95MS         float64 `json:"p95_ms"`
}

// PolicyDTO reflects active repo mode, unlock lease TTL, and TDD RED status.
type PolicyDTO struct {
	Mode             string `json:"mode"`
	UnlockRemainingS int64  `json:"unlock_remaining_s"`
	TDDStatus        string `json:"tdd_status"`
}

func buildSeries(entries []ports.TelemetryEntry) []TimeBucket {
	if len(entries) == 0 {
		return []TimeBucket{}
	}
	buckets := maxSeriesBuckets
	if len(entries) < buckets {
		buckets = len(entries)
	}
	size := int(math.Ceil(float64(len(entries)) / float64(buckets)))
	out := make([]TimeBucket, 0, buckets)
	for i := 0; i < len(entries); i += size {
		end := i + size
		if end > len(entries) {
			end = len(entries)
		}
		slice := entries[i:end]
		lats := make([]float64, 0, len(slice))
		allow, hits := 0, 0
		for _, e := range slice {
			lats = append(lats, e.LatencyMS)
			switch e.Decision {
			case domain.DecisionAllow:
				allow++
			case domain.DecisionDeny, domain.DecisionForceAsk, domain.DecisionWarn:
				hits++
			}
		}
		sort.Float64s(lats)
		label := slice[len(slice)-1].TS
		if len(label) >= 16 {
			label = label[11:16]
		}
		out = append(out, TimeBucket{
			Label:         label,
			Allow:         allow,
			Interventions: hits,
			P50MS:         app.PercentileFloat(lats, 50),
			P95MS:         app.PercentileFloat(lats, 95),
		})
	}
	return out
}

func loadPolicyDTO(cfg domain.Config, repoRoot, dataDir string) PolicyDTO {
	dto := PolicyDTO{Mode: "normal", TDDStatus: "IDLE"}
	store := state.NewFileStore(dataDir)
	sessions, err := store.ListByRepo(repoRoot)
	if err != nil {
		return dto
	}
	now := time.Now().Unix()
	win := int64(cfg.TDD.RedWindowSeconds)
	if win <= 0 {
		win = config.DefaultRedWindowSec
	}
	for _, st := range sessions {
		if st.ConversationID == ports.RepoPolicyConvID && st.Policy != nil {
			if st.Policy.Mode != "" {
				dto.Mode = st.Policy.Mode
			}
			if rem := st.Policy.UnlockUntilUnix - now; rem > 0 {
				dto.UnlockRemainingS = rem
			}
			continue
		}
		if st.TDD != nil && win-(now-st.TDD.RedAtUnix) > 0 {
			dto.TDDStatus = "RED"
		}
	}
	return dto
}
