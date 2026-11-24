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
	if len(args) != 1 {
		usage()
	}
	switch args[0] {
	case "working", "blocked", "idle", "done":
	default:
		usage()
	}
	return setAgent(args[0])
}

func usage() {
	fmt.Fprintln(os.Stderr,
		"usage: aimux set working|blocked|idle|done | clear [PANE] | acknowledge [PANE] | list | count | pick | toast [done|blocked] [PANE]")
	os.Exit(2)
}
