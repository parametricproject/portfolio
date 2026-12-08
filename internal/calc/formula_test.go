package calc

import (
	"strings"
	"testing"
)

func TestFormula(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  Value
	}{
		{"=1+2*3", Number(7)}, {"=(-2+4)/4", Number(.5)}, {"=1e308*10", Error("overflow")}, {"=0/0", Error("division_by_zero")}, {"=IF(2<=3,SUM(1,2),1/0)", Number(3)},
		{"=SUM(\"words\",TRUE)", Number(0)}, {"=COUNT()", Number(0)}, {"=AVERAGE()", Error("empty")}, {"=AVERAGE(1,3)", Number(2)}, {"=MIN(-1,2)", Number(-1)}, {"=MAX(2,1)", Number(2)},
		{"=NOT(OR(FALSE,AND(FALSE,TRUE)))", Bool(true)}, {"=\"a\"\"b\"=\"a\"\"b\"", Bool(true)}, {"=1<>\"1\"", Error("type")}, {"=X(1)", Error("name")}, {"=1+", Error("syntax")}, {"=1;2", Error("syntax")}, {"=" + strings.Repeat("(", 33) + "1" + strings.Repeat(")", 33), Error("budget")},
	} {
		root, issue := Parse(tc.input)
		v := Error(issue)
		if issue == "" {
			budget := 10000
			v = Eval(root, nil, &budget)
		}
		if v != tc.want {
			t.Errorf("%s: %+v want %+v", tc.input, v, tc.want)
		}
	}
	if Literal("'=1") != Text("=1") {
		t.Fatal("literal escape")
	}
}
func TestA1(t *testing.T) {
	for _, s := range []string{"A1", "$A1", "A$1", "$IV$4096"} {
		r, c, ar, ac, ok := Address(s)
		if !ok || Label(r, c, ar, ac) != s {
			t.Fatal(s)
		}
	}
}

func BenchmarkEvaluate4096Values(b *testing.B) {
	root, issue := Parse("=AVERAGE(A1:A4096)")
	if issue != "" {
		b.Fatal(issue)
	}
	values := make([]Value, 4096)
	for i := range values {
		values[i] = Number(float64(i))
	}
	resolve := func(*Node) []Value { return values }
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		budget := 10000
		if got := Eval(root, resolve, &budget); got != Number(2047.5) {
			b.Fatal(got)
		}
	}
}
