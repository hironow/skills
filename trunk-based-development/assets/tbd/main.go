package main

import (
	"fmt"
	"io"
	"os"
	"runtime"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printUsage(stderr)
		return core.ExitConfigError
	}
	cmd, rest := args[0], args[1:]
	if code, ok := runCICommand(cmd, rest, stdout, stderr); ok {
		return code
	}
	switch cmd {
	case "version", "-v", "--version":
		fmt.Fprintf(stdout, "tbd %s (%s/%s)\n", version, runtime.GOOS, runtime.GOARCH)
		return core.ExitOK
	case "guard-tool":
		return runGuardTool(stdin, stdout, stderr, gitLookupTimeout)
	case "commit-msg":
		return runCommitMsg(rest, stderr)
	case "pre-push":
		return runPrePush(rest, stdin, stdout, stderr)
	case "check-commits":
		return runCheckCommits(rest, stdout, stderr)
	case "red-gate":
		return runRedGate(rest, stderr)
	case "build":
		return runBuild(rest, stdout, stderr)
	case "land":
		return runLand(rest, stdout, stderr)
	case "withdraw":
		return runWithdraw(rest, stdout, stderr)
	case "status":
		return runStatus(rest, stdout, stderr)
	case "release":
		return runRelease(rest, stdout, stderr)
	case "detect":
		return runDetect(rest, stdout, stderr)
	case "init":
		return runInit(rest, stdout, stderr)
	case "setup":
		return runSetup(rest, stdout, stderr)
	case "drift":
		return runDrift(rest, stdout, stderr)
	case "upgrade":
		return runUpgrade(rest, stdout, stderr)
	case "lock":
		return runLock(rest, stdout, stderr)
	case "apply-github":
		return runApplyGitHub(rest, stdout, stderr)
	case "badge":
		return runBadge(rest, stdout, stderr)
	case "-h", "--help", "help":
		printUsage(stdout)
		return core.ExitOK
	default:
		fmt.Fprintf(stderr, "tbd: unknown command %q\n", cmd)
		printUsage(stderr)
		return core.ExitConfigError
	}
}

func runCICommand(cmd string, args []string, stdout, stderr io.Writer) (int, bool) {
	switch cmd {
	case "build-needed":
		return runBuildNeeded(args, stdout, stderr), true
	case "queue-verify":
		return runQueueVerify(args, stdout, stderr), true
	case "queue-land":
		return runQueueLand(args, stdout, stderr), true
	case "queue-reject":
		return runQueueReject(args, stdout, stderr), true
	case "ask-approval":
		return runAskApproval(args, stdout, stderr), true
	case "approve-requeue":
		return runApproveRequeue(args, stdout, stderr), true
	case "called-checks":
		return runCalledChecks(args, stdout, stderr), true
	case "external-check":
		return runExternalCheck(args, stdout, stderr), true
	case "trunk-policy":
		return runTrunkPolicy(args, stdout, stderr), true
	case "on-red":
		return runOnRed(args, stderr), true
	case "on-green":
		return runOnGreen(args, stdout, stderr), true
	case "report-flaky":
		return runReportFlaky(args, stdout, stderr), true
	case "guard":
		return runGuard(args, stdout, stderr), true
	case "ensure-gh":
		return runEnsureGH(args, stdout, stderr), true
	case "audit":
		return runAudit(args, stdout, stderr), true
	default:
		return 0, false
	}
}

func printUsage(w io.Writer) {
	fmt.Fprintln(w, "usage: tbd <command> [args...]")
	fmt.Fprintln(w, "local / hook commands:")
	fmt.Fprintln(w, "  version, guard-tool, commit-msg, pre-push, check-commits, red-gate, build, land, status, withdraw, release")
	fmt.Fprintln(w, "CI commands:")
	fmt.Fprintln(w, "  build-needed, called-checks, external-check, queue-verify, queue-land, queue-reject,")
	fmt.Fprintln(w, "  ask-approval, approve-requeue, trunk-policy, on-red, on-green, report-flaky, guard, audit, ensure-gh")
	fmt.Fprintln(w, "setup / maintenance commands:")
	fmt.Fprintln(w, "  detect, init, setup, drift, upgrade, apply-github, badge, lock")
}
