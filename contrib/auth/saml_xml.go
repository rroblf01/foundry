package auth

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
)

// Minimal XML DOM used for SAML signature verification. It preserves raw
// namespace prefixes and element/attribute order so Exclusive XML
// Canonicalization can reproduce the bytes covered by XMLDSig.
type samlXMLAttr struct {
	Prefix string
	Local  string
	Value  string
}

type samlXMLPart struct {
	node     *samlXMLNode
	text     string
	isText   bool
	piTarget string
	piData   string
	isPI     bool
}

type samlXMLNode struct {
	Prefix   string
	Local    string
	Attrs    []samlXMLAttr
	Parts    []samlXMLPart
	Parent   *samlXMLNode
	Children []*samlXMLNode
}

func (n *samlXMLNode) attr(local string) (string, bool) {
	if n == nil {
		return "", false
	}
	for _, attr := range n.Attrs {
		if attr.Local == local && attr.Prefix != "xmlns" && !(attr.Prefix == "" && attr.Local == "xmlns") {
			return attr.Value, true
		}
	}
	return "", false
}

func (n *samlXMLNode) text() string {
	if n == nil {
		return ""
	}
	var builder strings.Builder
	for _, part := range n.Parts {
		if part.isText {
			builder.WriteString(part.text)
		} else if part.node != nil {
			builder.WriteString(part.node.text())
		}
	}
	return builder.String()
}

func (n *samlXMLNode) first(local string) *samlXMLNode {
	for _, child := range n.Children {
		if child.Local == local {
			return child
		}
	}
	return nil
}

// childrenNamed returns the direct children called local. Claims are read this
// way so that content nested elsewhere, such as inside the signature (which the
// digest does not cover), is never trusted.
func (n *samlXMLNode) childrenNamed(local string) []*samlXMLNode {
	var out []*samlXMLNode
	for _, child := range n.Children {
		if child.Local == local {
			out = append(out, child)
		}
	}
	return out
}

func (n *samlXMLNode) all(local string) []*samlXMLNode {
	var out []*samlXMLNode
	var walk func(*samlXMLNode)
	walk = func(current *samlXMLNode) {
		for _, child := range current.Children {
			if child.Local == local {
				out = append(out, child)
			}
			walk(child)
		}
	}
	walk(n)
	return out
}

func (n *samlXMLNode) descendants() []*samlXMLNode {
	var out []*samlXMLNode
	var walk func(*samlXMLNode)
	walk = func(current *samlXMLNode) {
		for _, child := range current.Children {
			out = append(out, child)
			walk(child)
		}
	}
	walk(n)
	return out
}

func parseSAMLXML(content []byte) (*samlXMLNode, error) {
	decoder := xml.NewDecoder(bytes.NewReader(content))
	decoder.Strict = true
	var root *samlXMLNode
	var stack []*samlXMLNode
	for {
		token, err := decoder.RawToken()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("auth: parse SAML XML: %w", err)
		}
		switch typed := token.(type) {
		case xml.StartElement:
			if len(stack) >= 128 {
				return nil, errors.New("auth: SAML XML nesting too deep")
			}
			node := &samlXMLNode{Prefix: typed.Name.Space, Local: typed.Name.Local}
			for _, attr := range typed.Attr {
				node.Attrs = append(node.Attrs, samlXMLAttr{
					Prefix: attr.Name.Space, Local: attr.Name.Local, Value: attr.Value,
				})
			}
			if len(stack) > 0 {
				parent := stack[len(stack)-1]
				node.Parent = parent
				parent.Children = append(parent.Children, node)
				parent.Parts = append(parent.Parts, samlXMLPart{node: node})
			} else {
				if root != nil {
					return nil, errors.New("auth: SAML XML has multiple roots")
				}
				root = node
			}
			stack = append(stack, node)
		case xml.EndElement:
			if len(stack) == 0 {
				return nil, errors.New("auth: unbalanced SAML XML")
			}
			stack = stack[:len(stack)-1]
		case xml.CharData:
			if len(stack) == 0 {
				continue
			}
			text := strings.ReplaceAll(string(typed), "\r\n", "\n")
			text = strings.ReplaceAll(text, "\r", "\n")
			parent := stack[len(stack)-1]
			parent.Parts = append(parent.Parts, samlXMLPart{text: text, isText: true})
		case xml.ProcInst:
			if len(stack) > 0 {
				parent := stack[len(stack)-1]
				parent.Parts = append(parent.Parts, samlXMLPart{piTarget: typed.Target, piData: string(typed.Inst), isPI: true})
			}
		case xml.Comment, xml.Directive:
			// Comments are omitted by the canonical XML 1.0 (non-comment) form.
		}
	}
	if root == nil {
		return nil, errors.New("auth: empty SAML XML")
	}
	return root, nil
}

func isNamespaceDecl(attr samlXMLAttr) bool {
	return attr.Prefix == "xmlns" || (attr.Prefix == "" && attr.Local == "xmlns")
}

func namespaceDeclPrefix(attr samlXMLAttr) string {
	if attr.Prefix == "xmlns" {
		return attr.Local
	}
	return ""
}

func namespaceScope(node *samlXMLNode, includeSelf bool) map[string]string {
	var chain []*samlXMLNode
	var current *samlXMLNode
	if includeSelf {
		current = node
	} else if node != nil {
		current = node.Parent
	}
	for current != nil {
		chain = append(chain, current)
		current = current.Parent
	}
	scope := map[string]string{"xml": "http://www.w3.org/XML/1998/namespace"}
	for i := len(chain) - 1; i >= 0; i-- {
		for _, attr := range chain[i].Attrs {
			if isNamespaceDecl(attr) {
				scope[namespaceDeclPrefix(attr)] = attr.Value
			}
		}
	}
	return scope
}

type canonicalOptions struct {
	exclusive         bool
	inclusivePrefixes map[string]bool
	exclude           *samlXMLNode
}

type canonicalWriter struct {
	buffer   strings.Builder
	rendered map[string]string
	options  canonicalOptions
}

func canonicalizeXML(node *samlXMLNode, options canonicalOptions) ([]byte, error) {
	if node == nil {
		return nil, errors.New("auth: cannot canonicalize nil XML node")
	}
	writer := &canonicalWriter{rendered: make(map[string]string), options: options}
	parentScope := namespaceScope(node, false)
	if err := writer.writeNode(node, parentScope); err != nil {
		return nil, err
	}
	return []byte(writer.buffer.String()), nil
}

func (w *canonicalWriter) writeNode(node *samlXMLNode, parentScope map[string]string) error {
	if node == nil || node == w.options.exclude {
		return nil
	}
	scope := make(map[string]string, len(parentScope)+4)
	for key, value := range parentScope {
		scope[key] = value
	}
	for _, attr := range node.Attrs {
		if isNamespaceDecl(attr) {
			scope[namespaceDeclPrefix(attr)] = attr.Value
		}
	}
	needed := make(map[string]string)
	utilized := make(map[string]bool)
	if w.options.exclusive {
		if node.Prefix != "" {
			utilized[node.Prefix] = true
		} else {
			utilized[""] = true
		}
		for _, attr := range node.Attrs {
			if isNamespaceDecl(attr) {
				continue
			}
			if attr.Prefix != "" && attr.Prefix != "xml" {
				utilized[attr.Prefix] = true
			}
		}
		for prefix := range w.options.inclusivePrefixes {
			utilized[prefix] = true
		}
		for prefix := range utilized {
			current := scope[prefix]
			if prefix != "" && current == "" {
				continue
			}
			if w.rendered[prefix] != current || (prefix == "" && current == "" && w.rendered[""] != "") {
				needed[prefix] = current
			}
		}
	} else {
		allPrefixes := make(map[string]bool)
		for prefix := range scope {
			allPrefixes[prefix] = true
		}
		for prefix := range w.rendered {
			allPrefixes[prefix] = true
		}
		for prefix := range allPrefixes {
			current := scope[prefix]
			if w.rendered[prefix] == current {
				continue
			}
			if prefix != "" && current == "" && w.rendered[prefix] == "" {
				continue
			}
			needed[prefix] = current
		}
	}
	if _, exists := needed[""]; !exists {
		// Default namespace is only rendered when it actually differs.
	}
	prefixes := make([]string, 0, len(needed))
	for prefix := range needed {
		if prefix == "xml" {
			continue
		}
		prefixes = append(prefixes, prefix)
	}
	sort.Strings(prefixes)
	w.buffer.WriteByte('<')
	if node.Prefix != "" {
		w.buffer.WriteString(node.Prefix)
		w.buffer.WriteByte(':')
	}
	w.buffer.WriteString(node.Local)
	for _, prefix := range prefixes {
		uri := needed[prefix]
		if prefix == "" {
			w.buffer.WriteString(` xmlns="`)
		} else {
			w.buffer.WriteString(` xmlns:`)
			w.buffer.WriteString(prefix)
			w.buffer.WriteString(`="`)
		}
		w.buffer.WriteString(escapeCanonicalAttr(uri))
		w.buffer.WriteByte('"')
		w.rendered[prefix] = uri
	}
	type attrEntry struct {
		attr samlXMLAttr
		uri  string
	}
	attrs := make([]attrEntry, 0, len(node.Attrs))
	for _, attr := range node.Attrs {
		if isNamespaceDecl(attr) {
			continue
		}
		uri := ""
		if attr.Prefix == "xml" {
			uri = "http://www.w3.org/XML/1998/namespace"
		} else if attr.Prefix != "" {
			uri = scope[attr.Prefix]
		}
		attrs = append(attrs, attrEntry{attr: attr, uri: uri})
	}
	sort.SliceStable(attrs, func(i, j int) bool {
		if attrs[i].uri != attrs[j].uri {
			return attrs[i].uri < attrs[j].uri
		}
		return attrs[i].attr.Local < attrs[j].attr.Local
	})
	for _, entry := range attrs {
		w.buffer.WriteByte(' ')
		if entry.attr.Prefix != "" {
			w.buffer.WriteString(entry.attr.Prefix)
			w.buffer.WriteByte(':')
		}
		w.buffer.WriteString(entry.attr.Local)
		w.buffer.WriteString(`="`)
		w.buffer.WriteString(escapeCanonicalAttr(entry.attr.Value))
		w.buffer.WriteByte('"')
	}
	w.buffer.WriteByte('>')
	for _, part := range node.Parts {
		switch {
		case part.isText:
			w.buffer.WriteString(escapeCanonicalText(part.text))
		case part.isPI:
			w.buffer.WriteString("<?")
			w.buffer.WriteString(part.piTarget)
			if part.piData != "" {
				w.buffer.WriteByte(' ')
				w.buffer.WriteString(part.piData)
			}
			w.buffer.WriteString("?>")
		case part.node != nil:
			saved := make(map[string]string, len(w.rendered))
			for key, value := range w.rendered {
				saved[key] = value
			}
			if err := w.writeNode(part.node, scope); err != nil {
				return err
			}
			w.rendered = saved
		}
	}
	w.buffer.WriteString("</")
	if node.Prefix != "" {
		w.buffer.WriteString(node.Prefix)
		w.buffer.WriteByte(':')
	}
	w.buffer.WriteString(node.Local)
	w.buffer.WriteByte('>')
	return nil
}

func escapeCanonicalText(value string) string {
	value = strings.ReplaceAll(value, "&", "&amp;")
	value = strings.ReplaceAll(value, "<", "&lt;")
	value = strings.ReplaceAll(value, ">", "&gt;")
	value = strings.ReplaceAll(value, "\r", "&#xD;")
	return value
}

func escapeCanonicalAttr(value string) string {
	value = strings.ReplaceAll(value, "&", "&amp;")
	value = strings.ReplaceAll(value, "<", "&lt;")
	value = strings.ReplaceAll(value, `"`, "&quot;")
	value = strings.ReplaceAll(value, "\t", "&#x9;")
	value = strings.ReplaceAll(value, "\n", "&#xA;")
	value = strings.ReplaceAll(value, "\r", "&#xD;")
	return value
}
