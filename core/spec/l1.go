package spec

import (
	"fmt"

	"gopkg.in/yaml.v3"
)

// walkDocument runs L1 syntax validation over the parsed node tree and fills
// the decoded Workflow. L1 checks structure: required fields, field types,
// enums, patterns, unknown and duplicate keys. L1 is a pure function of the
// file, so it can run in CI without a runtime.
func (l *loader) walkDocument() {
	root := l.root
	if root.Kind == yaml.DocumentNode {
		if len(root.Content) == 0 {
			l.err("L1.document.empty", nil, "", "the spec file is empty")
			return
		}
		root = root.Content[0]
	}
	if root.Kind != yaml.MappingNode {
		l.err("L1.field.type", root, "", "the spec must be a mapping at the top level, got %s", nodeKindName(root))
		return
	}

	present := map[string]bool{}
	l.mapping("", root, nil, func(key string, kn, vn *yaml.Node) {
		present[key] = true
		l.record(key, vn)
		switch key {
		case "apiVersion":
			l.walkAPIVersion(vn)
		case "kind":
			l.walkKind(vn)
		case "metadata":
			l.walkMetadata(vn)
		case "inputs":
			l.walkInputs(vn)
		case "agents":
			l.walkAgents(vn)
		case "graph":
			l.walkGraph(vn)
		case "budget":
			l.walkBudget(vn)
		case "policies":
			l.walkPolicies(vn)
		default:
			l.err("L1.field.unknown", kn, key, "unknown top-level field %q (apiVersion, kind, metadata, inputs, agents, graph, budget, policies)", key)
		}
	})

	for _, req := range []string{"apiVersion", "kind", "metadata", "graph"} {
		if !present[req] {
			l.err("L1.field.required", root, req, "required top-level field %q is missing", req)
		}
	}
}

func (l *loader) walkAPIVersion(n *yaml.Node) {
	s, ok := l.str("apiVersion", n)
	if !ok {
		return
	}
	l.wf.APIVersion = s
	if s != APIVersion {
		l.err("L1.apiVersion.invalid", n, "apiVersion",
			"unsupported apiVersion %q: this build understands only %q; run `quad migrate` to convert an older spec", s, APIVersion)
	}
}

func (l *loader) walkKind(n *yaml.Node) {
	s, ok := l.str("kind", n)
	if !ok {
		return
	}
	l.wf.Kind = s
	if s != KindWorkflow {
		l.err("L1.field.enum", n, "kind", "kind must be %q, got %q", KindWorkflow, s)
	}
}

func (l *loader) walkMetadata(n *yaml.Node) {
	l.mapping("metadata", n, []string{"name", "labels"}, func(key string, kn, vn *yaml.Node) {
		switch key {
		case "name":
			s, ok := l.idPattern("metadata.name", vn)
			if ok {
				l.wf.Metadata.Name = s
			}
		case "labels":
			l.wf.Metadata.Labels = l.strMap("metadata.labels", vn)
		}
	})
	if _, ok := l.pos["metadata.name"]; !ok {
		l.err("L1.field.required", n, "metadata.name", "metadata.name is required")
	}
}

func (l *loader) walkInputs(n *yaml.Node) {
	if n.Kind == yaml.ScalarNode && n.Tag == "!!null" {
		return
	}
	l.sequence("inputs", n, func(i int, item *yaml.Node) {
		field := fmt.Sprintf("inputs[%d]", i)
		l.record(field, item)
		in := Input{}
		hasID := false
		l.mapping(field, item, []string{"id", "desc", "optional"}, func(key string, kn, vn *yaml.Node) {
			switch key {
			case "id":
				s, ok := l.idPattern(FieldPath(field, "id"), vn)
				if ok {
					in.ID = s
					hasID = true
				}
			case "desc":
				s, _ := l.str(FieldPath(field, "desc"), vn)
				in.Desc = s
			case "optional":
				b, ok := l.boolean(FieldPath(field, "optional"), vn)
				if ok {
					in.Optional = b
				}
			}
		})
		if !hasID {
			l.err("L1.field.required", item, FieldPath(field, "id"), "input %d has no id", i)
		}
		l.wf.Inputs = append(l.wf.Inputs, in)
	})
}

func (l *loader) walkAgents(n *yaml.Node) {
	if n.Kind == yaml.ScalarNode && n.Tag == "!!null" {
		return
	}
	l.sequence("agents", n, func(i int, item *yaml.Node) {
		field := fmt.Sprintf("agents[%d]", i)
		l.record(field, item)
		a := Agent{}
		hasID := false
		l.mapping(field, item, []string{"id", "adapter", "model", "concurrency", "config"}, func(key string, kn, vn *yaml.Node) {
			switch key {
			case "id":
				s, ok := l.idPattern(FieldPath(field, "id"), vn)
				if ok {
					a.ID = s
					hasID = true
				}
			case "adapter":
				a.Adapter, _ = l.str(FieldPath(field, "adapter"), vn)
			case "model":
				a.Model, _ = l.str(FieldPath(field, "model"), vn)
			case "concurrency":
				v, ok := l.int(FieldPath(field, "concurrency"), vn)
				if ok {
					a.Concurrency = v
				}
			case "config":
				a.Config = l.strMap(FieldPath(field, "config"), vn)
			}
		})
		if !hasID {
			l.err("L1.field.required", item, FieldPath(field, "id"), "agent %d has no id", i)
		}
		l.wf.Agents = append(l.wf.Agents, a)
	})
}

func (l *loader) walkGraph(n *yaml.Node) {
	if n.Kind == yaml.ScalarNode && n.Tag == "!!null" {
		l.err("L1.field.required", n, "graph", "the graph must declare at least one node")
		return
	}
	l.sequence("graph", n, func(i int, item *yaml.Node) {
		field := fmt.Sprintf("graph[%d]", i)
		l.record(field, item)
		node := Node{In: map[string]string{}, Out: map[string]Output{}}
		l.mapping(field, item, []string{"id", "agent", "needs", "in", "out", "retry", "timeout"}, func(key string, kn, vn *yaml.Node) {
			switch key {
			case "id":
				s, ok := l.idPattern(FieldPath(field, "id"), vn)
				if ok {
					node.ID = s
				}
			case "agent":
				node.Agent, _ = l.str(FieldPath(field, "agent"), vn)
			case "needs":
				node.Needs, _ = l.strList(FieldPath(field, "needs"), vn)
			case "in":
				node.In = l.refMap(FieldPath(field, "in"), vn)
			case "out":
				l.walkOutputs(field, vn, &node)
			case "retry":
				l.walkRetry(field, vn, &node)
			case "timeout":
				d, ok := l.duration(FieldPath(field, "timeout"), vn)
				if ok {
					node.Timeout = d
				}
			}
		})
		if node.ID == "" && !l.nodeHasID(field) {
			l.err("L1.field.required", item, FieldPath(field, "id"), "node %d has no id", i)
		}
		if node.Agent == "" && !l.nodeHasAgent(field) {
			l.err("L1.field.required", item, FieldPath(field, "agent"), "node %q has no agent", nodeDisplayName(node.ID, i))
		}
		l.wf.Graph = append(l.wf.Graph, node)
	})
}

// nodeHasID reports whether the id field was present (even if invalid).
func (l *loader) nodeHasID(field string) bool {
	_, ok := l.pos[FieldPath(field, "id")]
	return ok
}

// nodeHasAgent reports whether the agent field was present (even if invalid).
func (l *loader) nodeHasAgent(field string) bool {
	_, ok := l.pos[FieldPath(field, "agent")]
	return ok
}

func nodeDisplayName(id string, i int) string {
	if id != "" {
		return id
	}
	return fmt.Sprintf("#%d", i)
}

func (l *loader) walkOutputs(nodeField string, n *yaml.Node, node *Node) {
	field := FieldPath(nodeField, "out")
	if l.alias(n, field) {
		return
	}
	if n.Kind != yaml.MappingNode {
		if n.Kind == yaml.ScalarNode && n.Tag == "!!null" {
			return
		}
		l.err("L1.field.type", n, field, "expected a mapping of artifact names, got %s", nodeKindName(n))
		return
	}
	seen := map[string]bool{}
	for i := 0; i+1 < len(n.Content); i += 2 {
		kn, vn := n.Content[i], n.Content[i+1]
		name := kn.Value
		if seen[name] {
			l.err("L1.field.duplicate-key", kn, FieldPath(field, name), "duplicate key %q in mapping", name)
			continue
		}
		seen[name] = true
		outField := FieldPath(field, name)
		if !ValidID(name) {
			l.err("L1.field.pattern", kn, outField, "invalid artifact name %q: must match %s", name, IDPattern)
			continue
		}
		l.record(outField, vn)
		out := Output{}
		hasRequired := false
		mapped := l.mapping(outField, vn, []string{"path", "schema", "validator", "required"}, func(key string, kkn, vvn *yaml.Node) {
			switch key {
			case "path":
				out.Path, _ = l.str(FieldPath(outField, "path"), vvn)
			case "schema":
				out.Schema, _ = l.str(FieldPath(outField, "schema"), vvn)
			case "validator":
				out.Validator, _ = l.str(FieldPath(outField, "validator"), vvn)
			case "required":
				// Track presence, not validity: a present-but-invalid value
				// already has its own type error.
				hasRequired = true
				b, ok := l.boolean(FieldPath(outField, "required"), vvn)
				if ok {
					out.Required = b
				}
			}
		})
		// `required` is mandatory on every artifact (F-01 §4.3): it has no
		// default, so an artifact that omits it is an error, not an implicit
		// optional.
		if mapped && !hasRequired {
			l.err("L1.field.required", vn, FieldPath(outField, "required"),
				"artifact %q must declare required: true or required: false; the field has no default", name)
		}
		node.Out[name] = out
	}
}

func (l *loader) walkRetry(nodeField string, n *yaml.Node, node *Node) {
	field := FieldPath(nodeField, "retry")
	l.mapping(field, n, []string{"max", "backoff"}, func(key string, kn, vn *yaml.Node) {
		switch key {
		case "max":
			v, ok := l.int(FieldPath(field, "max"), vn)
			if ok {
				node.Retry.Max = v
			}
		case "backoff":
			d, ok := l.duration(FieldPath(field, "backoff"), vn)
			if ok {
				node.Retry.Backoff = d
			}
		}
	})
}

func (l *loader) walkBudget(n *yaml.Node) {
	l.mapping("budget", n, []string{"nodes", "tokens", "wall", "tool_calls"}, func(key string, kn, vn *yaml.Node) {
		switch key {
		case "nodes":
			v, ok := l.int("budget.nodes", vn)
			if ok {
				l.wf.Budget.Nodes = v
			}
		case "tokens":
			v, ok := l.int("budget.tokens", vn)
			if ok {
				l.wf.Budget.Tokens = v
			}
		case "wall":
			d, ok := l.duration("budget.wall", vn)
			if ok {
				l.wf.Budget.Wall = d
			}
		case "tool_calls":
			v, ok := l.int("budget.tool_calls", vn)
			if ok {
				l.wf.Budget.ToolCalls = v
			}
		}
	})
}

func (l *loader) walkPolicies(n *yaml.Node) {
	l.mapping("policies", n, []string{"permissions", "network", "env"}, func(key string, kn, vn *yaml.Node) {
		switch key {
		case "permissions":
			field := "policies.permissions"
			l.mapping(field, vn, []string{"default", "max"}, func(pkey string, pkn, pvn *yaml.Node) {
				switch pkey {
				case "default":
					l.wf.Policies.Permissions.Default, _ = l.strList(FieldPath(field, "default"), pvn)
				case "max":
					l.wf.Policies.Permissions.Max, _ = l.strList(FieldPath(field, "max"), pvn)
				}
			})
		case "network":
			field := "policies.network"
			l.mapping(field, vn, []string{"allow", "deny"}, func(pkey string, pkn, pvn *yaml.Node) {
				switch pkey {
				case "allow":
					l.wf.Policies.Network.Allow, _ = l.strList(FieldPath(field, "allow"), pvn)
				case "deny":
					l.wf.Policies.Network.Deny, _ = l.strList(FieldPath(field, "deny"), pvn)
				}
			})
		case "env":
			field := "policies.env"
			l.mapping(field, vn, []string{"allow"}, func(pkey string, pkn, pvn *yaml.Node) {
				if pkey == "allow" {
					l.wf.Policies.Env.Allow, _ = l.strList(FieldPath(field, "allow"), pvn)
				}
			})
		}
	})
}
