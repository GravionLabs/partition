package protocol

import "strings"

// SettingFlowPrefix starts the name of the setting of the instance that holds
// the limits of a policy of flows: flow:<policy>.
const SettingFlowPrefix = "flow:"

// FlowSetting is the name of the setting of a policy.
func FlowSetting(policy string) string { return SettingFlowPrefix + policy }

// FlowSettingPolicy is the policy a setting is of; false for another setting.
func FlowSettingPolicy(name string) (string, bool) {
	policy, ok := strings.CutPrefix(name, SettingFlowPrefix)
	return policy, ok && policy != ""
}

// FlowLimits is the value of the setting of a policy: the limits of a flows
// entry that are in the store. A key that is left out has the default of the
// binary.
type FlowLimits struct {
	Budget               *int                `json:"budget,omitempty"`
	ConflictBudget       *int                `json:"conflict_budget,omitempty"`
	ChecksTimeoutMinutes *int                `json:"checks_timeout_minutes,omitempty"`
	BaseTimeoutMinutes   *int                `json:"base_timeout_minutes,omitempty"`
	RepeatReview         *string             `json:"repeat_review,omitempty"`
	Reproduction         *string             `json:"reproduction,omitempty"`
	Pictures             []string            `json:"pictures,omitempty"`
	Roles                map[string]FlowRole `json:"roles,omitempty"`
}

// FlowRole is what the setting of a policy holds of one role.
type FlowRole struct {
	Tier string `json:"tier"`
}
