package operation_setting

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// Only a listed inviter manages its invitees' wallets; a user nobody invited
// (inviter 0) never does, whatever the list holds.
func TestManagesWalletOfMatchesListedInvitersOnly(t *testing.T) {
	s := AffiliateSetting{ManagedWalletInviters: "4242\n12, 345"}
	assert.True(t, s.ManagesWalletOf(4242))
	assert.True(t, s.ManagesWalletOf(12))
	assert.True(t, s.ManagesWalletOf(345))
	assert.False(t, s.ManagesWalletOf(607))
	assert.False(t, s.ManagesWalletOf(0))
	empty := AffiliateSetting{}
	assert.False(t, empty.ManagesWalletOf(4242))
}

func TestValidateManagedWalletInviters(t *testing.T) {
	assert.NoError(t, ValidateAffiliateOption("managed_wallet_inviters", ""))
	assert.NoError(t, ValidateAffiliateOption("managed_wallet_inviters", "4242\n12,345"))
	assert.Error(t, ValidateAffiliateOption("managed_wallet_inviters", "user@example.com"))
	assert.Error(t, ValidateAffiliateOption("managed_wallet_inviters", "4242\n0"))
	assert.Error(t, ValidateAffiliateOption("managed_wallet_inviters", "-5"))
}

func TestCodeBonusMatchesTheWholeCode(t *testing.T) {
	s := AffiliateSetting{CodeBonuses: "wang 50\r\n\n  rutube_ru   12.5 \nbroken\nzero 0"}
	assert.Equal(t, 50.0, s.CodeBonus("wang"))
	assert.Equal(t, 50.0, s.CodeBonus("Wang"))
	assert.Equal(t, 12.5, s.CodeBonus("rutube_ru"))
	for _, code := range []string{"", "wan", "wang2", "50", "broken", "zero"} {
		assert.Zero(t, s.CodeBonus(code), code)
	}
}

func TestValidateCodeBonuses(t *testing.T) {
	for _, value := range []string{"", "\n", "wang 50", "wang 50\nmagpie 0.01\n", "wang\t1000"} {
		assert.NoError(t, ValidateAffiliateOption("code_bonuses", value), value)
	}
	for _, value := range []string{"wang", "wang 0", "wang -5", "wang 1000.01", "wang 5000", "wang 1e3", "wang NaN", "wang 50 60", "wa 50", "wang 50\nWANG 60", "wang 50,magpie 60"} {
		assert.Error(t, ValidateAffiliateOption("code_bonuses", value), value)
	}
}
