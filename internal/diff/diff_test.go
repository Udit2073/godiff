package diff

import "testing"

func TestCompare(t *testing.T) {
	v, e := Compare([]string{"A", "B", "C"}, []string{"A", "X", "B", "C"})
	if e != nil || len(v) != 4 || v[1] != (Change{"added", "X"}) {
		t.Fatalf("%v %v", v, e)
	}
}
func TestJSON(t *testing.T) {
	a, e := Parse([]byte(`{"b":2,"a":1}`), "a.json", false)
	if e != nil {
		t.Fatal(e)
	}
	b, e := Parse([]byte(`{"a":1,"b":2}`), "b.json", false)
	if e != nil {
		t.Fatal(e)
	}
	v, e := Compare(a, b)
	if e != nil {
		t.Fatal(e)
	}
	for _, c := range v {
		if c.Type != "unchanged" {
			t.Fatal(c)
		}
	}
}
func BenchmarkCompare(b *testing.B) {
	for i := 0; i < b.N; i++ {
		Compare([]string{"A", "B", "C"}, []string{"A", "X", "C"})
	}
}
