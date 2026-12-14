package sourcegate

import (
	"testing"
	"testing/fstest"
)

func TestSelectProductionSources(t *testing.T) {
	root := fstest.MapFS{"src/app.rs": {}, "src/target/generated.rs": {}, "src/app.tsx": {}, "src/app.test.tsx": {}, "src/app.py": {}, "src/tests/check.py": {}}
	for lang, want := range map[string]string{"rust": "src/app.rs", "ts": "src/app.tsx", "python": "src/app.py"} {
		files, err := collect(root, []string{"src"}, lang)
		if err != nil || len(files) != 1 || !files[want] || grammar(want) == nil {
			t.Fatalf("%s: %v, %v", lang, files, err)
		}
	}
}
