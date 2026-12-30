package controller

import (
	"testing"

	"github.com/QuantumNous/new-api/setting/seedanceroute_setting"
	"github.com/stretchr/testify/assert"
)

func TestSeedance26FlashYouzanAdminState(t *testing.T) {
	state := doubaoRouteAdminState()
	assert.Equal(t, seedanceroute_setting.Seedance26FlashModel, state["seedance_26_flash_model"])
	assert.Equal(t, seedanceroute_setting.Seedance26FlashYouzanPrimaryModel, state["seedance_26_flash_youzan_model"])
	assert.Equal(t, seedanceroute_setting.Seedance26FlashM1Model, state["seedance_26_flash_m1_model"])
	assert.Equal(t, seedanceroute_setting.Seedance26FlashRouteTargets(), state["seedance_26_flash_youzan_targets"])
	assert.Contains(t, state, "seedance_26_flash_youzan_enabled")
	assert.Contains(t, state, "seedance_26_flash_youzan_target")
}
