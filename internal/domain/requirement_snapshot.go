package domain

// RequirementInputRelPath is the frozen requirement snapshot materialized in
// every run workspace before the first node executes.
const RequirementInputRelPath = ".agentflow/inputs/requirements/requirement.md"

type RequirementDocSnapshot struct {
	DocID        string `json:"docId"`
	CategoryPath string `json:"categoryPath,omitempty"`
	Title        string `json:"title"`
	Version      int    `json:"version"`
	ContentHash  string `json:"contentHash,omitempty"`
}

// RequirementSnapshot is the immutable requirement context frozen into a run.
type RunRequirementSnapshot struct {
	Title       string                    `json:"title"`
	Period      string                    `json:"period,omitempty"`
	ScopeNotes  string                    `json:"scopeNotes,omitempty"`
	Acceptance  string                    `json:"acceptance,omitempty"`
	Documents   []RequirementDocSnapshot  `json:"documents,omitempty"`
	Markdown    string                    `json:"markdown,omitempty"`
}
