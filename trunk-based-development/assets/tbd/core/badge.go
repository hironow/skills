package core

import "fmt"

func RenderBadgeSVG(mode string) (string, error) {
	var color string
	switch mode {
	case "queue":
		color = "#2da44e"
	case "direct":
		color = "#9a6700"
	default:
		return "", fmt.Errorf("mode must be queue or direct, got %q", mode)
	}
	const label = "trunk-based"
	const labelWidth = 82
	valueWidth := len(mode)*7 + 10
	totalWidth := labelWidth + valueWidth
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="20" role="img" aria-label="%s: %s">
<title>%s: %s</title>
<rect width="%d" height="20" fill="#555"/>
<rect x="%d" width="%d" height="20" fill="%s"/>
<g fill="#fff" font-family="Verdana,DejaVu Sans,sans-serif" font-size="11" text-anchor="middle">
<text x="%d" y="14">%s</text>
<text x="%d" y="14">%s</text>
</g>
</svg>
`, totalWidth, label, mode, label, mode, labelWidth, labelWidth, valueWidth, color, labelWidth/2, label, labelWidth+valueWidth/2, mode), nil
}

func BadgeMarkdown(mode, repoSlug string) string {
	wf := "https://github.com/" + repoSlug + "/actions/workflows/tbd-trunk.yaml"
	return fmt.Sprintf("![trunk-based: %s](.tbd/badge.svg) [![tbd-trunk](%s/badge.svg)](%s)", mode, wf, wf)
}
