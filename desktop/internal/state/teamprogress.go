package state

// TeamProgress is where the work of a team stands, as
// orchestration.getTeamProgress answers (OrchestrationV2TeamProgress in
// packages/contracts/src/orchestrationV2.ts).
type TeamProgress struct {
	Steps  []TeamStep  `json:"steps"`  // of a Fixed team, in its order
	Rounds *TeamRounds `json:"rounds"` // nil while no failed review counts
}

type TeamStep struct {
	Step    string `json:"step"`
	State   string `json:"state"` // todo, running, done, skipped, or one a newer server has
	CanSkip bool   `json:"canSkip"`
	CanUndo bool   `json:"canUndo"`
}

// TeamRounds are the fixes since a failed review.
type TeamRounds struct {
	Used    int  `json:"used"`
	Limit   int  `json:"limit"`
	Waiting bool `json:"waiting"` // the lead waits for the user
}

// ReviewVerdict is a reviewer's answer to each check (AgentTeamReviewVerdict in
// packages/contracts/src/agentTeam.ts).
type ReviewVerdict struct {
	Outcome  string        `json:"outcome"` // pass, fail, not_verified or missing
	Checks   []ReviewCheck `json:"checks"`
	Findings []string      `json:"findings"`
}

type ReviewCheck struct {
	Check  string `json:"check"`
	Status string `json:"status"`
	Reason string `json:"reason"`
}
