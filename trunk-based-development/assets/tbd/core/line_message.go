package core

import (
	"fmt"
	"strings"
)

// Message is the message of the commit that keeps the line. state is the line as JSON.
func (l Line) Message(state string) string {
	if l.Title == "" {
		return state
	}
	return l.Title + "\n\n" + state
}

// StateOf returns the JSON in a message: it begins at the first line that begins with a brace.
func StateOf(message string) string {
	for rest := message; rest != ""; _, rest, _ = strings.Cut(rest, "\n") {
		if strings.HasPrefix(rest, "{") {
			return rest
		}
	}
	return ""
}

func (l Line) say(what string) Line {
	if l.Title != "" {
		what = l.Title + "。" + what
	}
	l.Title = what
	return l
}

func (l Line) sayOf(number int, what string) Line {
	return l.say(fmt.Sprintf("変更 %d: %s", number, what))
}

func (r Result) words() string {
	switch r {
	case ResultPassed:
		return "検査に通った"
	case ResultFailed:
		return "検査に落ちた"
	case ResultNone:
		return "検査が結果を出さずに止まった"
	case ResultAsked:
		return "人の承認を待つ"
	default:
		return "検査をやり直す"
	}
}

func (k MoveKind) words() string {
	switch k {
	case MoveLand:
		return "trunk に入った"
	case MoveReject:
		return "不合格なので queue から外した"
	case MoveWithdraw:
		return "取り下げられた"
	case MoveSetAside:
		return "人を待つ。ほかの変更は先に進む"
	default:
		return "出し直しになった"
	}
}
