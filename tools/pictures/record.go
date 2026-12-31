package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"time"
)

const (
	recordingTries  = 3
	recordingFailed = "recording failed"
)

var pauseBeforeTheNextTry = 2 * time.Second

func recordTapes(root string, tapes []string) error {
	for _, tape := range tapes {
		path := "assets/tapes/" + tape + ".tape"
		if err := recordTape(root, path); err != nil {
			return fmt.Errorf("%s: %w", tape, err)
		}
		if err := compressGifOf(root, path); err != nil {
			return err
		}
	}
	return nil
}

func recordTape(root, tape string) error {
	var err error
	for range recordingTries {
		var output []byte
		output, err = runVisibly(root, "vhs", tape)
		if err == nil || !bytes.Contains(output, []byte(recordingFailed)) {
			return err
		}
		time.Sleep(pauseBeforeTheNextTry)
	}
	return fmt.Errorf("failed %d times: %w", recordingTries, err)
}

func runVisibly(root, program string, args ...string) ([]byte, error) {
	command := exec.Command(program, args...)
	command.Dir = root
	return runShowing(os.Stdout, command)
}

func runShowing(screen io.Writer, command *exec.Cmd) ([]byte, error) {
	var output bytes.Buffer
	command.Stdout = io.MultiWriter(screen, &output)
	command.Stderr = command.Stdout
	err := command.Run()
	return output.Bytes(), err
}
