// fakeagent mimics a coding agent: it makes a few file changes in separate
// bursts (with pauses so the recorder can poll them as distinct steps),
// prints progress, and can exit non-zero via FAKEAGENT_EXIT.
package main

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

func write(name, content string) {
	if err := os.WriteFile(name, []byte(content), 0o644); err != nil {
		panic(err)
	}
	fmt.Println("agent: wrote", name)
}

func pause() { time.Sleep(350 * time.Millisecond) }

func main() {
	pause()
	write("step1.txt", "created by agent step 1\n")
	fmt.Println("agent: running tests...")
	pause()
	write("main.txt", "modified by agent (wrong direction)\n")
	pause()
	write("wrong.txt", "this file should not exist after rewind\n")
	os.Remove("todelete.txt")
	fmt.Println("agent: oops, broke the build")
	pause()
	write("step2.txt", "created later\n")
	fmt.Println("agent: done (not really)")

	if v := os.Getenv("FAKEAGENT_EXIT"); v != "" {
		if code, err := strconv.Atoi(v); err == nil && code != 0 {
			os.Exit(code)
		}
	}
}
