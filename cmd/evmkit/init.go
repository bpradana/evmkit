package main

import (
	"embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/bpradana/evmkit/config"
	"github.com/spf13/cobra"
)

//go:embed templates/init/*.tmpl
var starterTemplates embed.FS

var starterModulePath = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*(/[A-Za-z0-9._~-]+)+$`)

func newInitCommand() *cobra.Command {
	var directory, module, project string

	cmd := &cobra.Command{
		Use:   "init --module example.com/myapp",
		Short: "Create an EVM project with an offline transaction test",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if project != "" {
				if module != "" {
					return fmt.Errorf("init: select either --project or --module")
				}

				return writeProjectConfig(directory, project)
			}

			if !starterModulePath.MatchString(module) {
				return fmt.Errorf("init: provide a Go module path such as example.com/myapp")
			}

			if err := scaffold(directory, module); err != nil {
				return err
			}

			_, err := fmt.Fprintf(cmd.OutOrStdout(), "Created %s. Run go mod tidy and go test ./... there.\n", directory)

			return err
		},
	}

	cmd.Flags().StringVar(&directory, "dir", ".", "Destination directory")
	cmd.Flags().StringVar(&module, "module", "", "Go module path")
	cmd.Flags().StringVar(&project, "project", "", "Create only a project configuration with this name")

	return cmd
}

func scaffold(directory, module string) error {
	entries, err := starterTemplates.ReadDir("templates/init")
	if err != nil {
		return err
	}

	for _, entry := range entries {
		path := filepath.Join(directory, starterFilename(entry.Name()))
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			if err == nil {
				return fmt.Errorf("init: %s already exists", path)
			}

			return err
		}
	}

	if err := os.MkdirAll(directory, 0o755); err != nil {
		return err
	}

	for _, entry := range entries {
		data, err := starterTemplates.ReadFile("templates/init/" + entry.Name())
		if err != nil {
			return err
		}

		name := starterFilename(entry.Name())
		if name == "evmkit.yaml" {
			project := filepath.Base(module)
			if !config.ValidName(project) {
				project = "evm-project"
			}

			data = []byte(strings.ReplaceAll(string(data), "@PROJECT@", project))
		}

		if name == "go.mod" {
			data = []byte(strings.ReplaceAll(string(data), "@MODULE@", module))
		}

		path := filepath.Join(directory, name)

		file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			return err
		}

		if _, err := file.Write(data); err != nil {
			_ = file.Close()
			return err
		}

		if err := file.Close(); err != nil {
			return err
		}
	}

	return nil
}

func starterFilename(templateName string) string {
	name := strings.TrimSuffix(templateName, ".tmpl")
	if name == "env.example" {
		return "." + name
	}

	return name
}

func writeProjectConfig(directory, name string) error {
	if !config.ValidName(name) {
		return fmt.Errorf("init: invalid project name")
	}

	data, err := starterTemplates.ReadFile("templates/init/evmkit.yaml.tmpl")
	if err != nil {
		return err
	}

	if err := os.MkdirAll(directory, 0o755); err != nil {
		return err
	}

	file, err := os.OpenFile(filepath.Join(directory, "evmkit.yaml"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}

	_, err = file.WriteString(strings.ReplaceAll(string(data), "@PROJECT@", name))

	return errors.Join(err, file.Close())
}
