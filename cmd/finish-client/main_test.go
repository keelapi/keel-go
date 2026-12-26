package main

import "testing"

func TestFinish(t *testing.T) {
	got, err := finish([]byte("\treturn c.Client.Do(req)\n"))
	if err != nil || string(got) != "\treturn c.send(req)\n" {
		t.Fatalf("got %q, %v", got, err)
	}
	for _, source := range []string{"", "no client here", "\treturn c.send(req)\n", "\treturn c.Client.Do(req)\n\treturn c.Client.Do(request)\n"} {
		if _, err := finish([]byte(source)); err == nil {
			t.Fatalf("%q: want an error", source)
		}
	}
}
