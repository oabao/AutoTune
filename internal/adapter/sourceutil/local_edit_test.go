package sourceutil

import "testing"

func TestLocalImplementationEdit(t *testing.T) {
	cases := []struct {
		file, old, new string
		local          bool
	}{
		{"p.go", "package p\nfunc f() int { return 1 }", "package p\nfunc f() int { return 2 }\n", true},
		{"p.go", "package p\nvar s = \"return 1\"", "package p\nvar s = \"return 2\"", false},
		{"p.go", "package p\nfunc f() int { return 1 }", "package p\nfunc f() int { return other() }", false},
		{"p.js", "function f(){ return 1; }", "function f(){ return 2; }", true},
		{"p.js", "function f(){ return send(1); }", "function f(){ return send(2); }", false},
		{"p.js", "function f(){return 'return 1';}", "function f(){return 'return 2';}", false},
		{"p.js", "function f(){return 1;} function g(){return 2;}", "function f(){return 2;} function g(){return 3;}", false},
	}
	for _, tc := range cases {
		if got := LocalImplementationEdit(tc.file, tc.old, tc.new); got != tc.local {
			t.Errorf("%s: %q -> %q: local=%v, want %v", tc.file, tc.old, tc.new, got, tc.local)
		}
	}
}
