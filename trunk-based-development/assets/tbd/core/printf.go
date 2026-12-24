package core

import (
	"regexp"
	"strconv"
	"strings"
)

const (
	patPrintfVerb = `%(?:%|[-+ #0]*(?:\*|[0-9]+)?(?:\.(?:\*|[0-9]*))?[a-zA-Z])`
	patEscape     = `\\(?:x[0-9a-fA-F]{1,2}|u[0-9a-fA-F]{1,4}|U[0-9a-fA-F]{1,8}|[0-7]{1,4}|.)`
)

// formatPrintf returns what the shell's printf prints for a format and its
// arguments. It uses the format again as long as arguments are left.
func formatPrintf(args []string) string {
	if len(args) > 0 && args[0] == "--" {
		args = args[1:]
	}
	if len(args) == 0 {
		return ""
	}
	format, rest := unescape(args[0]), args[1:]
	reVerb := regexp.MustCompile(patPrintfVerb)
	var out strings.Builder
	for {
		left := len(rest)
		out.WriteString(reVerb.ReplaceAllStringFunc(format, func(verb string) string {
			if verb == "%%" {
				return "%"
			}
			if len(rest) == 0 {
				return ""
			}
			value := rest[0]
			rest = rest[1:]
			if strings.HasSuffix(verb, "b") {
				return unescape(value)
			}
			return value
		}))
		if len(rest) == 0 || len(rest) == left || out.Len() > maxGuardTotalBytes {
			return out.String()
		}
	}
}

// unescape reads the backslash escapes of printf, echo -e and $'...'.
func unescape(text string) string {
	if !strings.Contains(text, `\`) {
		return text
	}
	return regexp.MustCompile(patEscape).ReplaceAllStringFunc(text, func(escape string) string {
		switch c := escape[1]; {
		case c == 'n':
			return "\n"
		case c == 't':
			return "\t"
		case c == '\\' || c == '\'' || c == '"':
			return string(c)
		case c == 'x' && len(escape) > 2:
			return byteText(escape[2:], 16)
		case (c == 'u' || c == 'U') && len(escape) > 2:
			code, _ := strconv.ParseInt(escape[2:], 16, 32)
			return string(rune(code))
		case '0' <= c && c <= '7':
			return byteText(escape[1:], 8)
		default:
			return escape
		}
	})
}

func byteText(digits string, base int) string {
	code, err := strconv.ParseUint(digits, base, 8)
	if err != nil {
		return digits
	}
	return string([]byte{byte(code)})
}
