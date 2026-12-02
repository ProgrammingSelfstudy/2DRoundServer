package login

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSkillPreviewCapacityAndRecovery(t *testing.T) {
	for i := 0; i < cap(previewSlots); i++ {
		previewSlots <- struct{}{}
	}
	t.Cleanup(func() {
		for len(previewSlots) > 0 {
			<-previewSlots
		}
	})
	s := new(Server)
	request := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		s.skillPreview(w, httptest.NewRequest(http.MethodGet, "/client/skills/preview?bid=invalid", nil))
		return w
	}
	if w := request(); w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") == "" {
		t.Fatalf("busy preview %d", w.Code)
	}
	<-previewSlots
	if w := request(); w.Code != http.StatusBadRequest || len(previewSlots) != cap(previewSlots)-1 {
		t.Fatalf("normal validation did not release its slot: %d", w.Code)
	}
}
