package migrations

import (
	"sort"

	"github.com/rroblf01/foundry/v3/apps"
)

// inferCrossAppDependencies returns dependencies on the migrations of other
// applications whose tables are referenced by the operations. This ensures
// foreign keys are created after their target tables exist.
func inferCrossAppDependencies(app string, operations []Operation, tableApps map[string]string, planned map[string]string) []Dependency {
	dependencyByKey := make(map[string]Dependency)
	addTable := func(table string) {
		if table == "" || isPrerequisiteTable(table) {
			return
		}
		targetApp := tableApps[table]
		if targetApp == "" || targetApp == app {
			return
		}
		if name, ok := planned[targetApp]; ok {
			dep := Dependency{App: targetApp, Name: name}
			dependencyByKey[migrationKey(dep.App, dep.Name)] = dep
			return
		}
		if leaves := LeafMigrations(targetApp); len(leaves) > 0 {
			for _, leaf := range leaves {
				dep := Dependency{App: targetApp, Name: leaf.Name}
				dependencyByKey[migrationKey(dep.App, dep.Name)] = dep
			}
			return
		}
		if _, installed := apps.Get(targetApp); !installed {
			// Integrated packages such as auth own their tables through
			// migration prerequisites and do not register an app config or
			// migration file to depend on.
			return
		}
		dep := Dependency{App: targetApp, Name: NextName(targetApp)}
		dependencyByKey[migrationKey(dep.App, dep.Name)] = dep
	}

	for _, operation := range operations {
		switch typed := operation.(type) {
		case CreateModel:
			if typed.Unmanaged {
				continue
			}
			for _, field := range typed.Fields {
				addTable(field.TargetTable)
			}
		case AddField:
			addTable(typed.Field.TargetTable)
		case AlterField:
			addTable(typed.Field.TargetTable)
		case AlterJoinTable:
			addTable(typed.JoinTable.TargetTable)
		case CreateJoinTable:
			addTable(typed.JoinTable.OwnerTable)
			addTable(typed.JoinTable.TargetTable)
		}
	}

	dependencies := make([]Dependency, 0, len(dependencyByKey))
	for _, dep := range dependencyByKey {
		dependencies = append(dependencies, dep)
	}
	sort.Slice(dependencies, func(i, j int) bool {
		if dependencies[i].App != dependencies[j].App {
			return dependencies[i].App < dependencies[j].App
		}
		return dependencies[i].Name < dependencies[j].Name
	})
	return dependencies
}

func appendUniqueDependencies(existing, extra []Dependency) []Dependency {
	seen := make(map[string]bool, len(existing)+len(extra))
	out := make([]Dependency, 0, len(existing)+len(extra))
	for _, list := range [][]Dependency{existing, extra} {
		for _, dep := range list {
			key := migrationKey(dep.App, dep.Name)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, dep)
		}
	}
	return out
}
