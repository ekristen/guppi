package common

import (
	"github.com/urfave/cli/v3"
)

var commands = make(map[string][]*cli.Command)

// RegisterSubcommand registers a command under a group.
func RegisterSubcommand(group string, command *cli.Command) {
	commands[group] = append(commands[group], command)
}

// GetSubcommands returns the commands registered under a group.
func GetSubcommands(group string) []*cli.Command {
	return commands[group]
}

// RegisterCommand registers a command under the main group.
func RegisterCommand(command *cli.Command) {
	commands["_main_"] = append(commands["_main_"], command)
}

// GetCommands returns the main group's commands.
func GetCommands() []*cli.Command {
	return commands["_main_"]
}
