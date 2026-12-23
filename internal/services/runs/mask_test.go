package runs

import (
	"fmt"
	"strings"
	"testing"

	"jidoka/internal/model"
)

// A cut through a secret must not leave its beginning or end behind: the
// texts are masked before they are capped (J6, J7).
func TestSecretAtTheCapMasked(t *testing.T) {
	const value = "hunter2-hunter2-hunter2"
	const halfOutput = 128 << 10 // head kept by proc, half of 256 KiB

	fill := func(n int) string { return fmt.Sprintf("head -c %d /dev/zero | tr '\\0' 'x'", n) }
	for name, script := range map[string]string{
		"output head": fill(halfOutput-10) + "; printf %s \"$MINE\"; " + fill(2*halfOutput),
		"output tail": fill(2*halfOutput) + "; printf %s \"$MINE\"; " + fill(halfOutput-10),
		"summary":     "(" + fill(summaryMax-10) + "; printf %s \"$MINE\") > \"$JIDOKA_SUMMARY\"",
		"notify":      "(" + fill(notifyMax-10) + "; printf %s \"$MINE\") > \"$JIDOKA_NOTIFY\"",
		"killed":      "printf %s \"${MINE%-*}\"",
	} {
		t.Run(name, func(t *testing.T) {
			e := setup(t)
			if err := e.sec.Set("MINE", value, "test"); err != nil {
				t.Fatal(err)
			}
			j := job(t, script+"\n")
			j.Secrets = []string{"MINE"}

			r := e.exec(j, model.TrigManual)
			if r.State != model.RunOK {
				t.Fatalf("run: %s %+v", r.State, r.Error)
			}
			for _, text := range []string{r.Output, r.Summary, r.Message} {
				if strings.Contains(text, "hunt") || strings.Contains(text, "unter2") {
					t.Errorf("part of the secret left: …%q", text[max(0, len(text)-60):])
				}
			}
		})
	}
}
