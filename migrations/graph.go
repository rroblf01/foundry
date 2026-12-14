package migrations

import (
	"fmt"
	"sort"
	"strings"
)

// GraphNode is one migration in the dependency graph.
type GraphNode struct {
	Key          string
	App          string
	Name         string
	Dependencies []string
}

// Graph is a dependency graph of migrations.
type Graph struct {
	Nodes   []GraphNode
	Missing []string
}

// BuildGraph resolves migration dependencies and rejects cycles. Missing
// dependencies are returned in Graph.Missing.
func BuildGraph(all []*Migration) (Graph, error) {
	byKey := make(map[string]*Migration, len(all))
	aliases := make(map[string]string)
	for _, migration := range all {
		key := migrationKey(migration.App, migration.Name)
		byKey[key] = migration
		for _, replaced := range migration.Replaces {
			aliases[replaced] = key
		}
	}
	first := func(app string) string {
		candidate := ""
		for key := range byKey {
			if strings.HasPrefix(key, app+".") && (candidate == "" || key < candidate) {
				candidate = key
			}
		}
		return candidate
	}
	graph := Graph{}
	seenMissing := make(map[string]bool)
	for _, migration := range all {
		node := GraphNode{
			Key:  migrationKey(migration.App, migration.Name),
			App:  migration.App,
			Name: migration.Name,
		}
		for _, dependency := range migration.Dependencies {
			key := migrationKey(dependency.App, dependency.Name)
			if dependency.Name == "__first__" {
				key = first(dependency.App)
			}
			if target, ok := aliases[key]; ok {
				key = target
			}
			if _, ok := byKey[key]; !ok {
				if !seenMissing[key] {
					seenMissing[key] = true
					graph.Missing = append(graph.Missing, key)
				}
				continue
			}
			node.Dependencies = append(node.Dependencies, key)
		}
		sort.Strings(node.Dependencies)
		graph.Nodes = append(graph.Nodes, node)
	}
	sort.Slice(graph.Nodes, func(i, j int) bool { return graph.Nodes[i].Key < graph.Nodes[j].Key })
	sort.Strings(graph.Missing)
	if cycle := graph.findCycle(); len(cycle) > 0 {
		return Graph{}, fmt.Errorf("migrations: dependency cycle: %s", strings.Join(cycle, " -> "))
	}
	return graph, nil
}

func (g Graph) findCycle() []string {
	state := make(map[string]int, len(g.Nodes))
	edges := make(map[string][]string, len(g.Nodes))
	for _, node := range g.Nodes {
		edges[node.Key] = node.Dependencies
	}
	var stack []string
	var visit func(string) []string
	visit = func(key string) []string {
		switch state[key] {
		case 2:
			return nil
		case 1:
			for i, candidate := range stack {
				if candidate == key {
					return append(append([]string(nil), stack[i:]...), key)
				}
			}
			return []string{key, key}
		}
		state[key] = 1
		stack = append(stack, key)
		for _, next := range edges[key] {
			if cycle := visit(next); len(cycle) > 0 {
				return cycle
			}
		}
		stack = stack[:len(stack)-1]
		state[key] = 2
		return nil
	}
	for _, node := range g.Nodes {
		if cycle := visit(node.Key); len(cycle) > 0 {
			return cycle
		}
	}
	return nil
}

// Leaves returns the migrations that no other migration depends on.
func (g Graph) Leaves() []string {
	referenced := make(map[string]bool)
	for _, node := range g.Nodes {
		for _, dependency := range node.Dependencies {
			referenced[dependency] = true
		}
	}
	var leaves []string
	for _, node := range g.Nodes {
		if !referenced[node.Key] {
			leaves = append(leaves, node.Key)
		}
	}
	sort.Strings(leaves)
	return leaves
}

// Branches returns apps with more than one leaf.
func (g Graph) Branches() map[string][]string {
	branches := make(map[string][]string)
	for _, leaf := range g.Leaves() {
		app := strings.SplitN(leaf, ".", 2)[0]
		branches[app] = append(branches[app], leaf)
	}
	for app, leaves := range branches {
		if len(leaves) < 2 {
			delete(branches, app)
		}
	}
	return branches
}

// String renders the graph in a stable, grep-friendly text form.
func (g Graph) String(filter string) string {
	var builder strings.Builder
	current := ""
	for _, node := range g.Nodes {
		if filter != "" && node.App != filter {
			continue
		}
		if node.App != current {
			current = node.App
			builder.WriteString(current)
			builder.WriteByte('\n')
		}
		builder.WriteString("  ")
		builder.WriteString(node.Name)
		if len(node.Dependencies) > 0 {
			builder.WriteString(" <- ")
			builder.WriteString(strings.Join(node.Dependencies, ", "))
		}
		builder.WriteByte('\n')
	}
	if g.Missing != nil {
		builder.WriteString("missing: ")
		builder.WriteString(strings.Join(g.Missing, ", "))
		builder.WriteByte('\n')
	}
	return builder.String()
}
