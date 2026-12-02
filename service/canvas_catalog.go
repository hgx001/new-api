package service

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
)

// CanvasCatalogAvailability is what the pricing catalog knows about one model.
type CanvasCatalogAvailability struct {
	Endpoints []constant.EndpointType
}

// CanvasCatalogModel is what the infinite canvas receives for one model: the
// name to request and the tab it belongs to.
//
// Groups are deliberately not part of the public status payload: the groups a
// model is sold in are per-user information (a token can only use the groups of
// its own user), so the canvas resolves them from the user-scoped pricing
// response instead of leaking the admin's global list on /api/status.
type CanvasCatalogModel struct {
	Model      string `json:"model"`
	Capability string `json:"capability"`
}

// BuildCanvasCatalog turns the admin's ordered selection into the public list.
//
// Only models the platform currently sells are kept: a model that is no longer
// in the pricing catalog (all abilities disabled, or removed from every
// channel) must not linger in the canvas picker. Entries missing from
// `available` are dropped, and the surviving order is the admin's order.
func BuildCanvasCatalog(
	entries []operation_setting.CanvasModelEntry,
	available map[string]CanvasCatalogAvailability,
) []CanvasCatalogModel {
	catalog := make([]CanvasCatalogModel, 0, len(entries))
	for _, entry := range operation_setting.NormalizeCanvasModelEntries(entries) {
		availability, ok := available[entry.Model]
		if !ok {
			continue
		}
		capability, ok := common.ParseModelCapability(entry.Capability)
		if !ok {
			capability = common.DetectModelCapability(entry.Model, availability.Endpoints)
		}
		catalog = append(catalog, CanvasCatalogModel{
			Model:      entry.Model,
			Capability: string(capability),
		})
	}
	return catalog
}

// GetCanvasModelCatalog returns the canvas catalog for the current settings and
// the live pricing catalog. An empty setting means "no curation": the canvas
// falls back to every model the user's keys can reach.
func GetCanvasModelCatalog() []CanvasCatalogModel {
	entries := operation_setting.GetCanvasModelCatalogSetting().Entries
	if len(entries) == 0 {
		return []CanvasCatalogModel{}
	}
	available := make(map[string]CanvasCatalogAvailability)
	for _, pricing := range model.GetPricing() {
		available[pricing.ModelName] = CanvasCatalogAvailability{
			Endpoints: pricing.SupportedEndpointTypes,
		}
	}
	return BuildCanvasCatalog(entries, available)
}
