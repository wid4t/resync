package claude

import (
	"bufio"
	"fmt"
	"io"
	"strconv"
	"strings"

	"resync/shared"
)

// SelectModels prompts for an Anthropic-compatible provider and each Claude Code model slot.
func SelectModels(catalog shared.Catalog, input io.Reader, output io.Writer, init bool) (string, map[string]string, error) {
	var providers []shared.Provider
	for _, provider := range catalog.Providers {
		if provider.API == "anthropic-messages" {
			providers = append(providers, provider)
		}
	}
	if len(providers) == 0 {
		return "", nil, fmt.Errorf("shared catalog has no anthropic-messages providers")
	}
	reader := bufio.NewReader(input)
	selected := providers[0]
	if len(providers) > 1 {
		fmt.Fprintln(output, "Select Claude Code provider (one endpoint for all slots):")
		for i, provider := range providers {
			fmt.Fprintf(output, "  %d. %s\n", i+1, provider.Name)
		}
		index, err := choose(reader, output, len(providers), false)
		if err != nil {
			return "", nil, err
		}
		selected = providers[index-1]
	} else {
		fmt.Fprintln(output, "Claude Code provider:", selected.Name)
	}
	if selected.Name == "" || selected.BaseURL == "" || len(selected.Models) == 0 {
		return "", nil, fmt.Errorf("provider %q needs name, baseUrl and models", selected.Name)
	}
	models := make(map[string]string)
	for _, slot := range []string{"default", "opus", "fable", "sonnet", "haiku"} {
		fmt.Fprintf(output, "\nSelect %s model:\n", strings.ToUpper(slot[:1])+slot[1:])
		if init {
			fmt.Fprintln(output, "  0. Use Claude Code default (clear override)")
		} else {
			fmt.Fprintln(output, "  0. Keep current setting")
		}
		for i, model := range selected.Models {
			if model.ID == "" {
				return "", nil, fmt.Errorf("provider %q contains model without id", selected.Name)
			}
			fmt.Fprintf(output, "  %d. %s\n", i+1, model.ID)
		}
		index, err := choose(reader, output, len(selected.Models), true)
		if err != nil {
			return "", nil, fmt.Errorf("%s model: %w", slot, err)
		}
		if index > 0 {
			models[slot] = selected.Models[index-1].ID
		}
	}
	if len(models) == 0 {
		return "", nil, fmt.Errorf("no models selected; nothing synced")
	}
	return selected.Name, models, nil
}

func choose(reader *bufio.Reader, output io.Writer, max int, optional bool) (int, error) {
	for {
		fmt.Fprint(output, "> ")
		line, err := reader.ReadString('\n')
		if err != nil && err != io.EOF {
			return 0, err
		}
		choice := strings.TrimSpace(line)
		if err == io.EOF && choice == "" {
			return 0, fmt.Errorf("selection cancelled: input ended")
		}
		if choice == "" && optional {
			return 0, nil
		}
		index, parseErr := strconv.Atoi(choice)
		if parseErr == nil && index >= 0 && index <= max && (optional || index > 0) {
			return index, nil
		}
		if err == io.EOF {
			return 0, fmt.Errorf("selection cancelled: input ended")
		}
		min := 1
		if optional {
			min = 0
		}
		fmt.Fprintf(output, "Choose a number between %d and %d.\n", min, max)
	}
}
