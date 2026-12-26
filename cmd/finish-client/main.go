// Command finish-client applies keel-go's changes to the generated client that
// oapi-codegen has no option for. make generate runs it.
package main

import (
	"bytes"
	"fmt"
	"os"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: finish-client client.gen.go")
		os.Exit(2)
	}
	source, err := os.ReadFile(os.Args[1])
	if err == nil {
		source, err = finish(source)
	}
	if err == nil {
		err = os.WriteFile(os.Args[1], source, 0o644)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "finish-client: %v\n", err)
		os.Exit(1)
	}
}

// finish sends every generated request through KeelHTTPClient.send, which
// refuses redirects. It fails when the generator no longer writes the call it
// replaces, so that a generator upgrade cannot drop the check silently.
func finish(source []byte) ([]byte, error) {
	generated, ours := []byte("return c.Client.Do(req)\n"), []byte("return c.send(req)\n")
	if !bytes.Contains(source, generated) {
		return nil, fmt.Errorf("no %q in the generated client", generated)
	}
	source = bytes.ReplaceAll(source, generated, ours)
	if bytes.Contains(source, []byte("Client.Do(")) {
		return nil, fmt.Errorf("the generated client still sends a request without the redirect check")
	}
	return source, nil
}
