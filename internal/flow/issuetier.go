package flow

import "github.com/GravionLabs/partition/internal/protocol"

// keepText keeps what the flow needs of the text that was accepted.
func (d *decider) keepText(p acceptedPayload) {
	d.keepTouches(p)
	d.keepTier(p)
}

// keepTier keeps the tier of the text that was accepted, in every version: an
// acceptance from before the event carried one names none and changes nothing.
func (d *decider) keepTier(p acceptedPayload) {
	d.st.Tier = ""
	switch p.Tier {
	case protocol.TierFast, protocol.TierStandard, protocol.TierStrong:
		d.st.Tier = p.Tier
	}
}

// issueTier is the tier of the issue for a session that writes its code, that
// of the policy without one.
func (d *decider) issueTier() string {
	switch d.st.Tier {
	case protocol.TierFast:
		return protocol.TierFast
	case protocol.TierStrong:
		return d.policy.StrongTier
	}
	return d.policy.Tier
}

// tier is the tier of a session of a role before StrongFrom: that of the role,
// else the strong tier for a review, a repair or the check of a report, the
// tier of the issue for a session that writes code, and the policy's tier for
// the others.
func (d *decider) tier(role string) string {
	if t := d.policy.Roles[role].Tier; t != "" {
		return t
	}
	switch role {
	case RoleReview, RoleRepair, RoleCheckReport:
		return d.policy.StrongTier
	case RoleImplement, RoleFix:
		return d.issueTier()
	}
	return d.policy.Tier
}
