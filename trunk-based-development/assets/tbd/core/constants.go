package core

const (
	RejectJobName      = "reject"
	LandJobName        = "land"
	AskStepName        = "Keep the queue entry and ask for approval"
	NoResultStepName   = "Keep the queue entry when the check gave no result"
	WaitStepName       = "Keep the queue entry until the external check ends"
	VerifyCheckContext = "tbd-verify"
	GitHubActionsAppID = 15368
	BotUserName        = "github-actions[bot]"
	BotUserEmail       = "41898282+github-actions[bot]@users.noreply.github.com"
	LastGreenRef       = "refs/tbd/last-green"
	DefaultRunsOn      = "ubuntu-latest"
	ConfigPath         = ".tbd/config.yaml"
	LockPath           = ".tbd/tbd.lock"
	WorkflowsDir       = ".github/workflows/"
	ReleaseTagPrefix   = "tbd/v"
)

type LabelSpec struct {
	Name        string
	Color       string
	Description string
}

func DefaultLabels() []LabelSpec {
	return []LabelSpec{
		{Name: "trunk-red", Color: "B60205", Description: "trunk のビルドが赤"},
		{Name: "tbd-violation", Color: "D93F0B", Description: "TBD ポリシー違反"},
		{Name: "tbd-audit", Color: "FBCA04", Description: "TBD 監査"},
		{Name: "flaky-test", Color: "FBCA04", Description: "不安定なテスト（隔離か修正が必要）"},
		{Name: "in-progress", Color: "0E8A16", Description: "着手中（数時間おきに trunk へ統合する）"},
		{Name: "agent-ready", Color: "1D76DB", Description: "エージェントが着手してよい（書き込み権限のある人が付ける）"},
	}
}
