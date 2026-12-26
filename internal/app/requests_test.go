package app

import (
	"testing"

	"github.com/argentumseven/gigaputty/internal/model"
)

func TestQuestionsWithoutBody(t *testing.T) {
	r := &model.Request{Method: "POST", URL: "https://a/{{?Site}}", Body: `{"note": "{{?Reason}}"}`}
	for method, want := range map[string]int{"POST": 2, "GET": 1, "HEAD": 1} {
		r.Method = method
		if q, err := questions(r); err != nil || len(q) != want {
			t.Errorf("%s asks %d questions, %v", method, len(q), err)
		}
	}
}
