package api

import "testing"

func TestDemo(t *testing.T) {
	r, e := Run()
	if e != nil || r.Old.Status != 200 || r.New.Status != 200 || r.Old.Body == r.New.Body || len(r.Changes) == 0 {
		t.Fatalf("unexpected demo: %+v %v", r, e)
	}
}
