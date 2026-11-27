package main

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"syscall"
	"testing"
	"time"
)

func TestReplicatorChild(t *testing.T) {
	if os.Getenv("HUB_TEST_CHILD") != "1" {
		return
	}
	fmt.Println("ready")
	for {
		time.Sleep(time.Hour)
	}
}

func TestSignalFailureReapsChildBeforeReturning(t *testing.T) {
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(binary, "-test.run=^TestReplicatorChild$")
	cmd.Env = append(os.Environ(), "HUB_TEST_CHILD=1")
	output, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()
	line, err := bufio.NewReader(output).ReadString('\n')
	if err != nil || line != "ready\n" {
		t.Fatalf("child readiness %q %v", line, err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	var signal os.Signal = syscall.Signal(999999)
	if runtime.GOOS == "windows" {
		signal = os.Interrupt
	}
	if err = stopReplicator(cmd, done, signal); err == nil {
		t.Fatal("unsupported signal error was hidden")
	}
	if cmd.ProcessState == nil {
		t.Fatal("returned before waiting for child")
	}
}
