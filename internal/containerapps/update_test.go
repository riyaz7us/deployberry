package containerapps

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
)

// A failed update answers with its steps, so that the user sees which one failed.
func TestUpdateStepsOnFailure(t *testing.T) {
	openTestDB(t)
	app, _ := testApp(t, "", testTemplate)
	fakeCompose(t, nil)

	w := serve(http.MethodPost, "/applications/:id/update", fmt.Sprintf("/applications/%d/update", app.ID), "", updateApplicationManifest)
	var body struct {
		Success bool         `json:"success"`
		Steps   []StepResult `json:"steps"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if w.Code != http.StatusInternalServerError || len(body.Steps) != 1 || body.Steps[0].Name != "migrate" || body.Steps[0].Error == "" {
		t.Errorf("status %d, body %s; want 500 with the failed step", w.Code, w.Body)
	}
}
