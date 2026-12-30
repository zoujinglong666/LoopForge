package domain

import "time"

// BrowserVerification records the mandatory browser acceptance of a frontend
// project at a human approval gate. It lives on the approval NodeRun so one
// confirmation is bound to the exact attempt and rework counter: rejecting or
// retrying the node resets it, and an older attempt can never satisfy a newer
// gate.
type BrowserVerification struct {
	Frontend        bool      `json:"frontend"`
	Evidence        string    `json:"evidence,omitempty"`
	Required        bool      `json:"required"`
	Attempt         int       `json:"attempt"`
	ReworkCount     int       `json:"reworkCount"`
	OpenedAt        time.Time `json:"openedAt,omitzero"`
	OpenedBy        int64     `json:"openedBy,omitempty"`
	OpenedByName    string    `json:"openedByName,omitempty"`
	SessionID       string    `json:"sessionId,omitempty"`
	QAStatus        string    `json:"qaStatus,omitempty"`
	QAReportID      string    `json:"qaReportId,omitempty"`
	QAStartedAt     time.Time `json:"qaStartedAt,omitzero"`
	QAFinishedAt    time.Time `json:"qaFinishedAt,omitzero"`
	ConfirmedAt     time.Time `json:"confirmedAt,omitzero"`
	ConfirmedBy     int64     `json:"confirmedBy,omitempty"`
	ConfirmedByName string    `json:"confirmedByName,omitempty"`
}

// Matches reports whether the verification was recorded for the node's
// current attempt and rework count.
func (b *BrowserVerification) Matches(n *NodeRun) bool {
	return b != nil && n != nil && b.Attempt == n.Attempt && b.ReworkCount == n.ReworkCount
}

// BrowserAcceptanceRequired reports whether the node waits on a frontend
// project that must be accepted in a browser before approval.
func (n *NodeRun) BrowserAcceptanceRequired() bool {
	return n != nil && n.BrowserVerification != nil && n.BrowserVerification.Required
}

// BrowserAcceptanceOpened reports whether the current frontend attempt has
// opened its browser preview. Non-frontend nodes are always ready.
func (n *NodeRun) BrowserAcceptanceOpened() bool {
	if !n.BrowserAcceptanceRequired() {
		return true
	}
	b := n.BrowserVerification
	return b.Matches(n) && !b.OpenedAt.IsZero()
}

// BrowserAcceptanceQAPassed reports whether the automatic smoke and visual
// regression gate passed for the current attempt. Legacy verifications with
// no QA status remain valid; every new frontend gate records one.
func (n *NodeRun) BrowserAcceptanceQAPassed() bool {
	if !n.BrowserAcceptanceRequired() {
		return true
	}
	b := n.BrowserVerification
	if b == nil || !b.Matches(n) {
		return false
	}
	return b.QAStatus == "" || b.QAStatus == BrowserQAPassed
}

// BrowserAcceptanceConfirmed reports whether the current frontend attempt has
// opened the preview, passed the automatic QA gate and had a human confirm the
// browser acceptance.
func (n *NodeRun) BrowserAcceptanceConfirmed() bool {
	if !n.BrowserAcceptanceRequired() {
		return true
	}
	b := n.BrowserVerification
	return b.Matches(n) && !b.OpenedAt.IsZero() && n.BrowserAcceptanceQAPassed() && !b.ConfirmedAt.IsZero()
}
