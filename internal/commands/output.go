package commands

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"
	sigsyaml "sigs.k8s.io/yaml"
)

const (
	outputDefault = ""
	outputWide    = "wide"
	outputJSON    = "json"
	outputYAML    = "yaml"
)

func addOutputFlag(cmd *cobra.Command, usage string) {
	cmd.Flags().StringP("output", "o", "", usage)
}

func getOutputFormat(cmd *cobra.Command) (string, error) {
	return parseOutputFormat(cmd, outputWide, outputJSON, outputYAML)
}

func getStructuredOutputFormat(cmd *cobra.Command) (string, error) {
	return parseOutputFormat(cmd, outputJSON, outputYAML)
}

func parseOutputFormat(cmd *cobra.Command, allowed ...string) (string, error) {
	format, _ := cmd.Flags().GetString("output")
	format = strings.ToLower(strings.TrimSpace(format))
	if format == outputDefault {
		return format, nil
	}
	for _, a := range allowed {
		if format == a {
			return format, nil
		}
	}
	return "", fmt.Errorf("unsupported output format %q (supported: %s)", format, strings.Join(allowed, ", "))
}

func writeJSON(w io.Writer, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal json: %w", err)
	}
	data = append(data, '\n')
	_, err = w.Write(data)
	return err
}

func writeYAML(w io.Writer, v any) error {
	data, err := sigsyaml.Marshal(v)
	if err != nil {
		return fmt.Errorf("marshal yaml: %w", err)
	}
	_, err = w.Write(data)
	return err
}
