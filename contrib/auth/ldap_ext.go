package auth

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// LDAPEntry is an exported directory entry returned by LDAPSearch and schema
// helpers.
type LDAPEntry struct {
	DN         string
	Attributes map[string][]string
}

// First returns the first value of attribute using case-insensitive lookup.
func (e LDAPEntry) First(name string) string {
	for key, values := range e.Attributes {
		if strings.EqualFold(key, name) && len(values) > 0 {
			return strings.TrimSpace(values[0])
		}
	}
	return ""
}

func exportLDAPEntry(entry *ldapEntry) LDAPEntry {
	if entry == nil {
		return LDAPEntry{}
	}
	attributes := make(map[string][]string, len(entry.attributes))
	for key, values := range entry.attributes {
		attributes[key] = append([]string(nil), values...)
	}
	return LDAPEntry{DN: entry.dn, Attributes: attributes}
}

func importLDAPEntry(entry LDAPEntry) *ldapEntry {
	attributes := make(map[string][]string, len(entry.Attributes))
	for key, values := range entry.Attributes {
		attributes[key] = append([]string(nil), values...)
	}
	return &ldapEntry{dn: entry.DN, attributes: attributes}
}

// ---- SASL bind ----

func (c *ldapConnection) bindSASL(mechanism string, credentials []byte) (bool, error) {
	messageID := c.next
	c.next++
	mechanism = strings.ToUpper(strings.TrimSpace(mechanism))
	if mechanism == "" {
		mechanism = "PLAIN"
	}
	if mechanism != "PLAIN" && mechanism != "EXTERNAL" {
		return false, fmt.Errorf("auth: unsupported LDAP SASL mechanism %q", mechanism)
	}
	payload := berInteger(0x02, 3)
	payload = append(payload, berOctet(0x04, "")...)
	sasl := berOctet(0x04, mechanism)
	if mechanism == "PLAIN" {
		sasl = append(sasl, berOctet(0x04, string(credentials))...)
	} else if len(credentials) > 0 {
		sasl = append(sasl, berOctet(0x04, string(credentials))...)
	}
	payload = append(payload, berTLV(0xa3, sasl)...)
	if err := c.send(messageID, berTLV(0x60, payload)); err != nil {
		return false, err
	}
	responseID, tag, content, err := c.readMessage()
	if err != nil {
		return false, err
	}
	if responseID != messageID || tag != 0x61 {
		return false, errors.New("auth: unexpected LDAP bind response")
	}
	code, err := ldapResultCode(content)
	if err != nil {
		return false, err
	}
	if code == 0 {
		return true, nil
	}
	if code == 49 || code == 7 { // invalidCredentials or authMethodNotSupported
		return false, nil
	}
	return false, fmt.Errorf("auth: LDAP SASL bind failed with code %d", code)
}

func ldapBindSASLUser(ctx context.Context, config LDAPConfig, dn, username, password string) (bool, error) {
	client, err := dialLDAP(ctx, config)
	if err != nil {
		return false, err
	}
	defer client.close()
	mechanism := strings.ToUpper(strings.TrimSpace(config.SASLMechanism))
	if mechanism == "" {
		mechanism = "PLAIN"
	}
	var credentials []byte
	switch mechanism {
	case "PLAIN":
		authzid := config.SASLAuthorizationID
		if authzid == "" && dn != "" && strings.HasPrefix(strings.ToLower(dn), "uid=") {
			// A direct-DN bind commonly uses the DN as authorization identity.
			authzid = dn
		}
		credentials = []byte(authzid + "\x00" + username + "\x00" + password)
	case "EXTERNAL":
		credentials = nil
	default:
		return false, fmt.Errorf("auth: unsupported LDAP SASL mechanism %q", mechanism)
	}
	return client.bindSASL(mechanism, credentials)
}

// LDAPBindSASL authenticates on an LDAP connection using SASL. It is exposed
// for callers that manage their own connection flow.
func LDAPBindSASL(ctx context.Context, config LDAPConfig, username, password string) error {
	config = config.withDefaults()
	if strings.TrimSpace(config.URL) == "" {
		return errors.New("auth: LDAP URL is required")
	}
	dn := ""
	if config.UserDNFormat != "" {
		dn = strings.ReplaceAll(config.UserDNFormat, "%s", escapeLDAPDNValue(username))
	}
	ok, err := ldapBindSASLUser(ctx, config, dn, username, password)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("auth: LDAP SASL credentials were rejected")
	}
	return nil
}

// ---- Paged search, filters and referrals ----

func equalityFilter(attribute, value string) []byte {
	return berTLV(0xa3, append(berOctet(0x04, attribute), berOctet(0x04, value)...))
}

func presentFilter(attribute string) []byte {
	return berOctet(0x87, attribute)
}

func pagedResultsControl(size int, cookie []byte) []byte {
	inner := append(berInteger(0x02, int64(size)), berOctet(0x04, string(cookie))...)
	control := berOctet(0x04, "1.2.840.113556.1.4.319")
	control = append(control, berOctet(0x04, string(berTLV(0x30, inner)))...)
	return berTLV(0x30, control)
}

func parsePagedControl(controls []byte) ([]byte, bool) {
	if len(controls) == 0 {
		return nil, false
	}
	controlList, err := parseBERTLV(controls)
	if err != nil {
		return nil, false
	}
	for _, control := range controlList {
		if control.tag != 0x30 {
			continue
		}
		parts, err := parseBERTLV(control.value)
		if err != nil || len(parts) < 2 || parts[0].tag != 0x04 {
			continue
		}
		if string(parts[0].value) != "1.2.840.113556.1.4.319" {
			continue
		}
		valueIndex := 1
		if parts[valueIndex].tag == 0x01 && len(parts) > 2 {
			valueIndex++
		}
		if valueIndex >= len(parts) || parts[valueIndex].tag != 0x04 {
			continue
		}
		sequence, err := parseBERTLV(parts[valueIndex].value)
		if err != nil {
			continue
		}
		if len(sequence) == 1 && sequence[0].tag == 0x30 {
			sequence, err = parseBERTLV(sequence[0].value)
			if err != nil {
				continue
			}
		}
		if len(sequence) < 2 || sequence[0].tag != 0x02 || sequence[1].tag != 0x04 {
			continue
		}
		return append([]byte(nil), sequence[1].value...), true
	}
	return nil, false
}

func (c *ldapConnection) sendWithControls(messageID int, protocolOp []byte, controls []byte) error {
	payload := append(berInteger(0x02, int64(messageID)), protocolOp...)
	if len(controls) > 0 {
		payload = append(payload, berTLV(0xa0, controls)...)
	}
	_, err := c.conn.Write(berTLV(0x30, payload))
	return err
}

func parseReferralURLs(content []byte) []string {
	children, err := parseBERTLV(content)
	if err != nil {
		return nil
	}
	var urls []string
	for _, child := range children {
		if child.tag == 0x04 {
			urls = append(urls, string(child.value))
		}
	}
	return urls
}

func searchResultReferrals(content []byte) []string {
	children, err := parseBERTLV(content)
	if err != nil {
		return nil
	}
	for _, child := range children {
		if child.tag == 0xa3 {
			return parseReferralURLs(child.value)
		}
	}
	return nil
}

type ldapSearchPage struct {
	entries   []*ldapEntry
	referrals []string
	cookie    []byte
}

func (c *ldapConnection) searchPage(messageID int, baseDN string, scope int, filter []byte, attributes []string, deref int, sizeLimit int, pageSize int, cookie []byte) (*ldapSearchPage, error) {
	payload := berOctet(0x04, baseDN)
	payload = append(payload, berEnumerated(0x0a, scope)...)
	payload = append(payload, berEnumerated(0x0a, deref)...)
	payload = append(payload, berInteger(0x02, int64(sizeLimit))...)
	payload = append(payload, berInteger(0x02, 10)...)
	payload = append(payload, berTLV(0x01, []byte{0x00})...)
	payload = append(payload, filter...)
	var attrList []byte
	for _, name := range attributes {
		attrList = append(attrList, berOctet(0x04, name)...)
	}
	payload = append(payload, berTLV(0x30, attrList)...)
	var controls []byte
	if pageSize > 0 {
		controls = pagedResultsControl(pageSize, cookie)
	}
	if err := c.sendWithControls(messageID, berTLV(0x63, payload), controls); err != nil {
		return nil, err
	}
	page := &ldapSearchPage{}
	for {
		responseID, tag, content, responseControls, err := c.readMessageWithControls()
		if err != nil {
			return nil, err
		}
		if responseID != messageID {
			continue
		}
		switch tag {
		case 0x64:
			entry, err := parseLDAPEntry(content)
			if err != nil {
				return nil, err
			}
			page.entries = append(page.entries, entry)
		case 0x65:
			code, err := ldapResultCode(content)
			if err != nil {
				return nil, err
			}
			page.referrals = append(page.referrals, searchResultReferrals(content)...)
			if nextCookie, ok := parsePagedControl(responseControls); ok {
				page.cookie = nextCookie
			}
			if code != 0 && code != 32 && code != 10 {
				return nil, fmt.Errorf("auth: LDAP search failed with code %d", code)
			}
			if code == 10 {
				// Referral result; the URLs may be embedded in the result or
				// in a SearchResultReference message.
				page.referrals = append(page.referrals, searchResultReferrals(content)...)
			}
			return page, nil
		case 0x73:
			page.referrals = append(page.referrals, parseReferralURLs(content)...)
		}
	}
}

func (c *ldapConnection) searchAll(baseDN string, scope int, filter []byte, attributes []string, pageSize int) (*ldapSearchPage, error) {
	if pageSize <= 0 {
		c.next++
		return c.searchPage(c.next-1, baseDN, scope, filter, attributes, 0, 0, 0, nil)
	}
	result := &ldapSearchPage{}
	var cookie []byte
	for pageNumber := 0; pageNumber < 1000; pageNumber++ {
		page, err := c.searchPage(c.next, baseDN, scope, filter, attributes, 0, 0, pageSize, cookie)
		c.next++
		if err != nil {
			return nil, err
		}
		result.entries = append(result.entries, page.entries...)
		result.referrals = append(result.referrals, page.referrals...)
		if len(page.cookie) == 0 {
			break
		}
		if string(page.cookie) == string(cookie) {
			return nil, errors.New("auth: LDAP server returned the same paged-search cookie")
		}
		cookie = page.cookie
	}
	return result, nil
}

func ldapSearchConnection(ctx context.Context, config LDAPConfig, client *ldapConnection, baseDN string, scope int, filter []byte, attributes []string, pageSize int) ([]*ldapEntry, error) {
	return ldapSearchConnectionFilter(ctx, config, client, baseDN, scope, filter, attributes, pageSize, 0)
}

func ldapSearchConnectionFilter(ctx context.Context, config LDAPConfig, client *ldapConnection, baseDN string, scope int, filter []byte, attributes []string, pageSize int, depth int) ([]*ldapEntry, error) {
	page, err := client.searchAll(baseDN, scope, filter, attributes, pageSize)
	if err != nil {
		return nil, err
	}
	entries := page.entries
	if !config.FollowReferrals || len(page.referrals) == 0 {
		return entries, nil
	}
	maxDepth := config.MaxReferralHops
	if maxDepth <= 0 {
		maxDepth = 3
	}
	if depth >= maxDepth {
		return entries, nil
	}
	for _, referralURL := range page.referrals {
		refConfig := config
		refBase, refFilter, err := parseLDAPReferral(referralURL, baseDN, filter, attributes)
		if err != nil {
			continue
		}
		refConfig.URL = referralURLWithoutQuery(referralURL)
		refConfig.StartTLS = strings.HasPrefix(strings.ToLower(referralURL), "ldaps://") == false && config.StartTLS
		refClient, err := dialLDAP(ctx, refConfig)
		if err != nil {
			continue
		}
		if config.BindDN != "" {
			if ok, bindErr := refClient.bind(config.BindDN, config.BindPassword); bindErr != nil || !ok {
				refClient.close()
				continue
			}
		}
		refEntries, refErr := ldapSearchConnectionFilter(ctx, refConfig, refClient, refBase, 2, refFilter, attributes, pageSize, depth+1)
		refClient.close()
		if refErr == nil {
			entries = append(entries, refEntries...)
		}
	}
	return entries, nil
}

// LDAPSearch performs a directory search with optional paging and referral
// chasing. filter is a parsed LDAP filter (for example equalityFilter or a
// raw Filter value constructed with LDAPFilterPresent/LDAPFilterEquality).
func LDAPSearch(ctx context.Context, config LDAPConfig, baseDN string, scope int, filter string, attributes []string, pageSize int) ([]LDAPEntry, error) {
	config = config.withDefaults()
	if strings.TrimSpace(config.URL) == "" {
		return nil, errors.New("auth: LDAP URL is required")
	}
	client, err := dialLDAP(ctx, config)
	if err != nil {
		return nil, err
	}
	defer client.close()
	if config.BindDN != "" {
		ok, err := client.bind(config.BindDN, config.BindPassword)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, errors.New("auth: LDAP service bind failed")
		}
	}
	filterBER, err := encodeLDAPFilter(filter)
	if err != nil {
		return nil, err
	}
	if pageSize <= 0 {
		pageSize = config.PageSize
	}
	entries, err := ldapSearchConnectionFilter(ctx, config, client, baseDN, scope, filterBER, attributes, pageSize, 0)
	if err != nil {
		return nil, err
	}
	out := make([]LDAPEntry, 0, len(entries))
	for _, entry := range entries {
		out = append(out, exportLDAPEntry(entry))
	}
	return out, nil
}

func parseLDAPReferral(rawURL, defaultBase string, defaultFilter []byte, defaultAttrs []string) (string, []byte, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return "", nil, err
	}
	base := defaultBase
	if parsed.Path != "" {
		if decoded, err := url.PathUnescape(strings.TrimPrefix(parsed.Path, "/")); err == nil && decoded != "" {
			base = decoded
		}
	}
	filter := defaultFilter
	if parsed.RawQuery != "" {
		parts := strings.Split(parsed.RawQuery, "?")
		if len(parts) > 3 && parts[3] != "" {
			if decoded, err := url.QueryUnescape(parts[3]); err == nil {
				if parsedFilter, err := encodeLDAPFilter(decoded); err == nil {
					filter = parsedFilter
				}
			}
		}
	}
	return base, filter, nil
}

func referralURLWithoutQuery(rawURL string) string {
	if index := strings.IndexByte(rawURL, '?'); index >= 0 {
		rawURL = rawURL[:index]
	}
	return rawURL
}

// LDAPFilterEquality builds an LDAP equality filter string.
func LDAPFilterEquality(attribute, value string) string {
	return "(" + attribute + "=" + escapeLDAPFilterValue(value) + ")"
}

// LDAPFilterPresent builds an LDAP present filter string.
func LDAPFilterPresent(attribute string) string { return "(" + attribute + "=*)" }

func escapeLDAPFilterValue(value string) string {
	replacer := strings.NewReplacer(
		`\`, `\5c`, `*`, `\2a`, `(`, `\28`, `)`, `\29`, "\x00", `\00`,
	)
	return replacer.Replace(value)
}

// encodeLDAPFilter parses a practical subset of RFC 4515 string filters:
// equality, presence, substring, AND, OR and NOT.
func encodeLDAPFilter(filter string) ([]byte, error) {
	filter = strings.TrimSpace(filter)
	if filter == "" {
		return nil, errors.New("auth: empty LDAP filter")
	}
	node, rest, err := parseLDAPFilterStringDepth(filter, 0)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(rest) != "" {
		return nil, fmt.Errorf("auth: trailing LDAP filter data %q", rest)
	}
	return node, nil
}

func parseLDAPFilterString(input string) ([]byte, string, error) {
	return parseLDAPFilterStringDepth(input, 0)
}

func parseLDAPFilterStringDepth(input string, depth int) ([]byte, string, error) {
	if depth > 32 {
		return nil, input, errors.New("auth: LDAP filter nesting too deep")
	}
	input = strings.TrimLeft(input, " \t\r\n")
	if !strings.HasPrefix(input, "(") {
		return nil, input, errors.New("auth: LDAP filter must start with '('")
	}
	input = input[1:]
	if strings.HasPrefix(input, "&") || strings.HasPrefix(input, "|") || strings.HasPrefix(input, "!") {
		operator := input[0]
		input = input[1:]
		var parts [][]byte
		for {
			input = strings.TrimLeft(input, " \t\r\n")
			if strings.HasPrefix(input, ")") {
				input = input[1:]
				break
			}
			part, rest, err := parseLDAPFilterStringDepth(input, depth+1)
			if err != nil {
				return nil, input, err
			}
			parts = append(parts, part)
			input = rest
		}
		switch operator {
		case '&':
			return berTLV(0xa0, concatBER(parts)), input, nil
		case '|':
			return berTLV(0xa1, concatBER(parts)), input, nil
		case '!':
			if len(parts) != 1 {
				return nil, input, errors.New("auth: LDAP NOT filter needs one operand")
			}
			return berTLV(0xa2, parts[0]), input, nil
		}
	}
	end := strings.IndexByte(input, ')')
	if end < 0 {
		return nil, input, errors.New("auth: unterminated LDAP filter")
	}
	body := input[:end]
	input = input[end+1:]
	equals := strings.IndexByte(body, '=')
	if equals <= 0 {
		return nil, input, fmt.Errorf("auth: invalid LDAP filter component %q", body)
	}
	attribute := strings.TrimSpace(body[:equals])
	rawValue := body[equals+1:]
	if rawValue == "*" {
		return presentFilter(attribute), input, nil
	}
	// ">=" and "<=" reach here as an attribute ending in the comparison sign.
	for sign, tag := range map[string]byte{">": 0xa5, "<": 0xa6} {
		if name, ok := strings.CutSuffix(attribute, sign); ok {
			content := append(berOctet(0x04, strings.TrimSpace(name)), berOctet(0x04, unescapeLDAPFilter(rawValue))...)
			return berTLV(tag, content), input, nil
		}
	}
	if strings.Contains(rawValue, "*") {
		parts := strings.Split(rawValue, "*")
		var content []byte
		if parts[0] != "" {
			content = append(content, berOctet(0x80, unescapeLDAPFilter(parts[0]))...)
		}
		for _, middle := range parts[1 : len(parts)-1] {
			if middle != "" {
				content = append(content, berOctet(0x81, unescapeLDAPFilter(middle))...)
			}
		}
		if parts[len(parts)-1] != "" {
			content = append(content, berOctet(0x82, unescapeLDAPFilter(parts[len(parts)-1]))...)
		}
		return berTLV(0xa4, append(berOctet(0x04, attribute), berTLV(0x30, content)...)), input, nil
	}
	return berTLV(0xa3, append(berOctet(0x04, attribute), berOctet(0x04, unescapeLDAPFilter(rawValue))...)), input, nil
}

func concatBER(parts [][]byte) []byte {
	total := 0
	for _, part := range parts {
		total += len(part)
	}
	out := make([]byte, 0, total)
	for _, part := range parts {
		out = append(out, part...)
	}
	return out
}

func unescapeLDAPFilter(value string) string {
	var builder strings.Builder
	for i := 0; i < len(value); i++ {
		if value[i] == '\\' && i+2 < len(value) {
			hex := value[i+1 : i+3]
			var decoded byte
			ok := true
			for j := 0; j < 2; j++ {
				c := hex[j]
				var digit byte
				switch {
				case c >= '0' && c <= '9':
					digit = c - '0'
				case c >= 'a' && c <= 'f':
					digit = c - 'a' + 10
				case c >= 'A' && c <= 'F':
					digit = c - 'A' + 10
				default:
					ok = false
				}
				if !ok {
					break
				}
				decoded = decoded<<4 | digit
			}
			if ok {
				builder.WriteByte(decoded)
				i += 2
				continue
			}
		}
		builder.WriteByte(value[i])
	}
	return builder.String()
}

// ---- Password Modify extended operation (RFC 3062) ----

// LDAPPasswordModify sends an RFC 3062 Password Modify extended operation.
func LDAPPasswordModify(ctx context.Context, config LDAPConfig, userIdentity, oldPassword, newPassword string) error {
	config = config.withDefaults()
	if strings.TrimSpace(config.URL) == "" {
		return errors.New("auth: LDAP URL is required")
	}
	client, err := dialLDAP(ctx, config)
	if err != nil {
		return err
	}
	defer client.close()
	if config.BindDN != "" {
		ok, err := client.bind(config.BindDN, config.BindPassword)
		if err != nil {
			return err
		}
		if !ok {
			return errors.New("auth: LDAP service bind failed")
		}
	}
	messageID := client.next
	client.next++
	var body []byte
	if userIdentity != "" {
		body = append(body, berOctet(0x80, userIdentity)...)
	}
	if oldPassword != "" {
		body = append(body, berOctet(0x81, oldPassword)...)
	}
	if newPassword != "" {
		body = append(body, berOctet(0x82, newPassword)...)
	}
	requestName := berOctet(0x80, "1.3.6.1.4.1.4203.1.11.1")
	requestValue := berOctet(0x81, string(berTLV(0x30, body)))
	op := berTLV(0x77, append(requestName, requestValue...))
	if err := client.send(messageID, op); err != nil {
		return err
	}
	responseID, tag, content, err := client.readMessage()
	if err != nil {
		return err
	}
	if responseID != messageID || tag != 0x78 {
		return errors.New("auth: unexpected LDAP password modify response")
	}
	code, err := ldapResultCode(content)
	if err != nil {
		return err
	}
	if code != 0 {
		return fmt.Errorf("auth: LDAP password modify failed with code %d", code)
	}
	return nil
}

// ChangePassword changes a directory password using LDAPPasswordModify with
// the backend configuration.
func (b LDAPBackend) ChangePassword(ctx context.Context, userIdentity, oldPassword, newPassword string) error {
	return LDAPPasswordModify(ctx, b.Config, userIdentity, oldPassword, newPassword)
}

// ---- Schema introspection ----

// LDAPAttributeType is one parsed attributeTypes schema entry.
type LDAPAttributeType struct {
	OID        string
	Names      []string
	Definition string
}

// LDAPObjectClass is one parsed objectClasses schema entry.
type LDAPObjectClass struct {
	OID        string
	Names      []string
	Definition string
}

// LDAPSchema holds the schema discovered through the root DSE subschema
// subentry.
type LDAPSchema struct {
	SubschemaDN     string
	AttributeTypes  []LDAPAttributeType
	ObjectClasses   []LDAPObjectClass
	LDAPSyntaxes    []string
	MatchingRules   []string
	DITContentRules []string
}

// FetchLDAPSchema discovers the subschema subentry from the root DSE and
// parses its objectClasses and attributeTypes definitions.
func FetchLDAPSchema(ctx context.Context, config LDAPConfig) (*LDAPSchema, error) {
	config = config.withDefaults()
	if strings.TrimSpace(config.URL) == "" {
		return nil, errors.New("auth: LDAP URL is required")
	}
	client, err := dialLDAP(ctx, config)
	if err != nil {
		return nil, err
	}
	defer client.close()
	if config.BindDN != "" {
		ok, err := client.bind(config.BindDN, config.BindPassword)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, errors.New("auth: LDAP service bind failed")
		}
	}
	rootPage, err := client.searchAll("", 0, presentFilter("objectClass"), []string{"subschemaSubentry", "namingContexts"}, 0)
	if err != nil {
		return nil, err
	}
	subschemaDN := "cn=Subschema"
	if len(rootPage.entries) > 0 {
		if value := rootPage.entries[0].first("subschemaSubentry"); value != "" {
			subschemaDN = value
		}
	}
	page, err := client.searchAll(subschemaDN, 0, presentFilter("objectClass"),
		[]string{"objectClasses", "attributeTypes", "ldapSyntaxes", "matchingRules", "dITContentRules"}, 0)
	if err != nil {
		return nil, err
	}
	schema := &LDAPSchema{SubschemaDN: subschemaDN}
	if len(page.entries) == 0 {
		return schema, nil
	}
	entry := page.entries[0]
	for _, definition := range entry.attributes["objectClasses"] {
		if parsed, ok := parseLDAPObjectClass(definition); ok {
			schema.ObjectClasses = append(schema.ObjectClasses, parsed)
		}
	}
	for _, definition := range entry.attributes["attributeTypes"] {
		if parsed, ok := parseLDAPAttributeType(definition); ok {
			schema.AttributeTypes = append(schema.AttributeTypes, parsed)
		}
	}
	for key, values := range entry.attributes {
		switch strings.ToLower(key) {
		case "ldapsyntaxes":
			schema.LDAPSyntaxes = append(schema.LDAPSyntaxes, values...)
		case "matchingrules":
			schema.MatchingRules = append(schema.MatchingRules, values...)
		case "ditcontentrules":
			schema.DITContentRules = append(schema.DITContentRules, values...)
		}
	}
	return schema, nil
}

// LDAPAttribute looks up an attribute type by OID or name (case-insensitive).
func (s *LDAPSchema) LDAPAttribute(name string) (LDAPAttributeType, bool) {
	if s == nil {
		return LDAPAttributeType{}, false
	}
	for _, attribute := range s.AttributeTypes {
		if strings.EqualFold(attribute.OID, name) {
			return attribute, true
		}
		for _, candidate := range attribute.Names {
			if strings.EqualFold(candidate, name) {
				return attribute, true
			}
		}
	}
	return LDAPAttributeType{}, false
}

// LDAPObjectClassDefinition looks up an object class by OID or name.
func (s *LDAPSchema) LDAPObjectClassDefinition(name string) (LDAPObjectClass, bool) {
	if s == nil {
		return LDAPObjectClass{}, false
	}
	for _, class := range s.ObjectClasses {
		if strings.EqualFold(class.OID, name) {
			return class, true
		}
		for _, candidate := range class.Names {
			if strings.EqualFold(candidate, name) {
				return class, true
			}
		}
	}
	return LDAPObjectClass{}, false
}

func parseLDAPSchemaDefinition(definition string) (string, []string, bool) {
	definition = strings.TrimSpace(definition)
	if !strings.HasPrefix(definition, "(") {
		return "", nil, false
	}
	end := strings.LastIndex(definition, ")")
	if end <= 0 {
		return "", nil, false
	}
	body := strings.TrimSpace(definition[1:end])
	fields := strings.Fields(body)
	if len(fields) == 0 {
		return "", nil, false
	}
	oid := fields[0]
	var names []string
	upper := strings.ToUpper(body)
	if index := strings.Index(upper, " NAME "); index >= 0 {
		rest := strings.TrimSpace(body[index+6:])
		if strings.HasPrefix(rest, "'") {
			if closeIndex := strings.Index(rest[1:], "'"); closeIndex >= 0 {
				names = append(names, rest[1:1+closeIndex])
			}
		} else if strings.HasPrefix(rest, "(") {
			closeIndex := strings.Index(rest, ")")
			if closeIndex > 0 {
				for _, token := range strings.Split(rest[1:closeIndex], "'") {
					token = strings.TrimSpace(token)
					token = strings.Trim(token, "'$ ")
					if token != "" {
						names = append(names, token)
					}
				}
			}
		}
	}
	return oid, names, true
}

func parseLDAPAttributeType(definition string) (LDAPAttributeType, bool) {
	oid, names, ok := parseLDAPSchemaDefinition(definition)
	if !ok {
		return LDAPAttributeType{}, false
	}
	return LDAPAttributeType{OID: oid, Names: names, Definition: definition}, true
}

func parseLDAPObjectClass(definition string) (LDAPObjectClass, bool) {
	oid, names, ok := parseLDAPSchemaDefinition(definition)
	if !ok {
		return LDAPObjectClass{}, false
	}
	return LDAPObjectClass{OID: oid, Names: names, Definition: definition}, true
}
