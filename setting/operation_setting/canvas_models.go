package operation_setting

import (
	"strings"

	"github.com/QuantumNous/new-api/common"
)

// CanvasModelEntry is one model the admin wants the infinite canvas to offer.
//
// Capability is stored instead of derived so the admin can correct a model the
// name rules would place in the wrong tab; an empty value falls back to the
// detected capability.
type CanvasModelEntry struct {
	Model      string `json:"model"`
	Capability string `json:"capability,omitempty"`
}

// CanvasModelCatalogSetting holds the ordered list shown in the canvas. The
// array order IS the display order: index 0 shows first.
type CanvasModelCatalogSetting struct {
	Entries []CanvasModelEntry `json:"entries"`
}

// OptionCanvasModels is a flat option rather than a registered hierarchical
// setting: the value is one JSON document whose array order carries meaning, and
// the panel writes it as a whole instead of field by field.
const OptionCanvasModels = "canvas_models"

// ParseCanvasModelCatalogSetting reads the stored JSON. A malformed value is
// treated as "not configured" so a bad save cannot empty the canvas silently —
// the panel keeps showing what was stored.
func ParseCanvasModelCatalogSetting(raw string) CanvasModelCatalogSetting {
	setting := CanvasModelCatalogSetting{Entries: []CanvasModelEntry{}}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return setting
	}
	if err := common.UnmarshalJsonStr(trimmed, &setting); err != nil {
		return CanvasModelCatalogSetting{Entries: []CanvasModelEntry{}}
	}
	setting.Entries = NormalizeCanvasModelEntries(setting.Entries)
	return setting
}

// GetCanvasModelCatalogSetting returns the catalog currently stored in options.
func GetCanvasModelCatalogSetting() CanvasModelCatalogSetting {
	common.OptionMapRWMutex.RLock()
	raw := common.OptionMap[OptionCanvasModels]
	common.OptionMapRWMutex.RUnlock()
	return ParseCanvasModelCatalogSetting(raw)
}

// NormalizeCanvasModelEntries trims names, drops blanks and duplicates (first
// occurrence wins, so the admin's order is preserved) and drops capabilities
// that are not one of the four known modalities.
func NormalizeCanvasModelEntries(entries []CanvasModelEntry) []CanvasModelEntry {
	normalized := make([]CanvasModelEntry, 0, len(entries))
	seen := make(map[string]struct{}, len(entries))
	for _, entry := range entries {
		name := strings.TrimSpace(entry.Model)
		if name == "" {
			continue
		}
		if _, duplicated := seen[name]; duplicated {
			continue
		}
		seen[name] = struct{}{}
		capability := ""
		if parsed, ok := common.ParseModelCapability(entry.Capability); ok {
			capability = string(parsed)
		}
		normalized = append(normalized, CanvasModelEntry{Model: name, Capability: capability})
	}
	return normalized
}
