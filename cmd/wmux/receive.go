package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/superlucky84/wmux/internal/controller"
)

// runReceive returns a single instruction through the terminal tool's stdout in the original conversation.
func runReceive(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("receive", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	wait := flags.Duration("wait", 5*time.Minute, "수신 대기 시간")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || *wait < 0 {
		return fmt.Errorf("wmux receive [--wait 5m] 형식으로 실행해 주세요")
	}
	client, err := agentClient()
	if err != nil {
		return err
	}
	defer client.Close()
	params := map[string]any{"native_env": agentEnv()}
	if addr := os.Getenv("ANTIGRAVITY_LS_ADDRESS"); addr != "" {
		params["ls_address"] = addr
	}
	if tok := os.Getenv("ANTIGRAVITY_CSRF_TOKEN"); tok != "" {
		params["csrf_token"] = tok
	}
	timeout := time.NewTimer(*wait)
	defer timeout.Stop()
	poll := time.NewTicker(30 * time.Second)
	defer poll.Stop()
	for {
		var item controller.Received
		if err := callDaemon(client, "agent.receive", params, &item); err != nil {
			return err
		}
		params["target"] = item.Target
		if item.AttemptID != "" {
			if _, err := fmt.Fprintln(out, item.Payload); err != nil {
				return err
			}
			params["ack"] = item.AttemptID
			return callDaemon(client, "agent.receive", params, nil)
		}
		select {
		case <-timeout.C:
			_, err := fmt.Fprintln(out, "대기 시간 동안 도착한 지시가 없습니다.")
			return err
		case <-client.Events:
		case <-client.Resyncs:
		case <-poll.C:
		}
	}
}
