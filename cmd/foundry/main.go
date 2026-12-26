// Command foundry scaffolds Foundry projects and applications.
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/rroblf01/foundry/v3/internal/buildinfo"
	"github.com/rroblf01/foundry/v3/internal/scaffold"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "foundry: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		usage()
		return nil
	}
	switch args[0] {
	case "startproject":
		return startProject(args[1:])
	case "startapp":
		return startApp(args[1:])
	case "version", "-v", "--version":
		fmt.Printf("Foundry %s\n", buildinfo.Version)
		return nil
	case "help", "-h", "--help":
		usage()
		return nil
	default:
		usage()
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func usage() {
	fmt.Print(`Foundry command line

Usage:
  foundry startproject <name> [--module path] [--replace dir] [--dir dir]
  foundry startapp <name> [--dir project] [--module path] [--crud]
  foundry version
`)
}

func startProject(args []string) error {
	flags := flag.NewFlagSet("startproject", flag.ContinueOnError)
	dir := flags.String("dir", "", "destination directory (defaults to the project name)")
	module := flags.String("module", "", "Go module path (defaults to the project name)")
	replace := flags.String("replace", "", "local path to the Foundry module (development)")
	version := flags.String("version", "v3.14.0", "Foundry module version")
	name := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		name = args[0]
		args = args[1:]
	}
	if err := flags.Parse(args); err != nil {
		return err
	}
	if name == "" {
		if flags.NArg() != 1 {
			return fmt.Errorf("usage: foundry startproject <name>")
		}
		name = flags.Arg(0)
	}
	if err := scaffold.StartProject(scaffold.ProjectOptions{
		Dir:            *dir,
		Name:           name,
		Module:         *module,
		FoundryVersion: *version,
		ReplaceFoundry: *replace,
	}); err != nil {
		return err
	}
	target := name
	if *dir != "" {
		target = *dir
	}
	fmt.Printf("Project %s created in %s\n\nNext steps:\n  cd %s\n  go run . check\n  go run . migrate\n  go run . runserver\n", name, target, target)
	if *replace == "" {
		fmt.Printf("\nNote: the project requires github.com/rroblf01/foundry/v3 %s. Use --replace for a local checkout.\n", *version)
	}
	return nil
}

func startApp(args []string) error {
	flags := flag.NewFlagSet("startapp", flag.ContinueOnError)
	dir := flags.String("dir", ".", "project directory")
	module := flags.String("module", "", "Go module path (read from go.mod by default)")
	crud := flags.Bool("crud", false, "generate a complete CRUD starter (model, migration, views, templates, admin)")
	name := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		name = args[0]
		args = args[1:]
	}
	if err := flags.Parse(args); err != nil {
		return err
	}
	if name == "" {
		if flags.NArg() != 1 {
			return fmt.Errorf("usage: foundry startapp <name>")
		}
		name = flags.Arg(0)
	}
	modulePath := *module
	if modulePath == "" {
		resolved, err := scaffold.ModulePath(*dir)
		if err != nil {
			return err
		}
		modulePath = resolved
	}
	if err := scaffold.StartApp(scaffold.AppOptions{
		ProjectDir: *dir,
		Name:       name,
		Module:     modulePath,
		CRUD:       *crud,
	}); err != nil {
		return err
	}
	if *crud {
		fmt.Printf("CRUD starter %s created in %s/%s\n\n", name, *dir, name)
		fmt.Printf("If your project uses the startproject settings.go/urls.go it is already wired:\n")
		fmt.Printf("  go run . migrate\n  go run . runserver\n")
		fmt.Printf("Then open http://127.0.0.1:8000/%s/.\n\n", name)
		fmt.Printf("For a customised project, add %q to Settings.InstalledApps,\n", modulePath+"/"+name)
		fmt.Printf("import \"%s/%s\" and include %s.URLs under \"%s/\".\n", modulePath, name, name, name)
		return nil
	}
	fmt.Printf("Application %s created in %s/%s\n\nNext steps:\n", name, *dir, name)
	fmt.Printf("  1. Add %q to Settings.InstalledApps.\n", modulePath+"/"+name)
	fmt.Printf("  2. Import \"%s/%s\" (for example in main.go) and include its URLs.\n", modulePath, name)
	return nil
}
