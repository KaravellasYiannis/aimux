package main

import (
	"fmt"
	"os"
)

func main() {
	args := os.Args[1:]
	if len(args) == 0 {
		usage()
	}

	var err error
	switch args[0] {
	case "clear":
		err = clearAgent(targetPane(args[1:]))
	case "list":
		err = runList(args[1:])
	case "count":
		err = runCount(args[1:])
	case "acknowledge":
		err = acknowledge(targetPane(args[1:]))
	case "set":
		err = runSet(args[1:])
	case "session":
		if len(args) != 3 || args[1] == "" || len(args[1]) > 128 ||
			(!agentStatus(args[2]) && args[2] != "clear") {
			usage()
		}
		err = updateSessionStatus(localPane(), args[1], args[2])
	case "pick":
		if len(args) != 1 {
			usage()
		}
		err = pick()
	case "toast":
		err = runToast(args[1:])
	default:
		usage()
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "aimux %s: %v\n", args[0], err)
		os.Exit(1)
	}
}

func targetPane(args []string) string {
	switch len(args) {
	case 0:
		return localPane()
	case 1:
		return args[0]
	default:
		usage()
		return ""
	}
}

func runList(args []string) error {
	if len(args) != 0 {
		usage()
	}
	agents, err := loadAgents()
	if err != nil {
		return err
	}
	for _, agent := range agents {
		fmt.Printf("%s\t%s\t%s\t%s\n", agent.Pane, agent.Status, agent.Target, agent.Path)
	}
	return nil
}

func runCount(args []string) error {
	if len(args) != 0 {
		usage()
	}
	agents, err := loadAgents()
	if err != nil {
		return err
	}
	fmt.Println(countSummary(agents))
	return nil
}

func runSet(args []string) error {
	if len(args) != 1 || !agentStatus(args[0]) {
		usage()
	}
	return setAgent(args[0])
}

func agentStatus(status string) bool {
	switch status {
	case "working", "blocked", "idle", "done":
		return true
	}
	return false
}

func usage() {
	fmt.Fprintln(os.Stderr,
		"usage: aimux set working|blocked|idle|done | session ID working|blocked|idle|done|clear | clear [PANE] | acknowledge [PANE] | list | count | pick | toast [done|blocked] [PANE]")
	os.Exit(2)
}
