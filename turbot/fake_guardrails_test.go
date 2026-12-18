package turbot

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/machinebox/graphql"
	"github.com/turbot/terraform-provider-turbot/apiClient"
	"github.com/turbot/terraform-provider-turbot/apiClient/schemacheck"
)

// fakeGuardrails is the one fake Guardrails server the resource tests share. It is an HTTP server inside the test: no
// workspace, no credentials, no network beyond the loopback. It does three jobs.
//
//   - It records every request: the operation (the root field of the GraphQL document, such as createResource or
//     deleteGrant), whether it was a mutation, and its variables. Tests read them back with ops, input and callsTo.
//   - It keeps the objects a workspace would hold, each in the shape Guardrails gives it (a title, a nested turbot
//     object with an id, parentId, akas and tags). A read answers with the fields its document asks for, taken from
//     the object, so what a read returns is what the test put there. A create or an update stores the fields it was
//     sent, so a read after a write returns what the write said. The server computes only what Guardrails computes:
//     the id, the directory type, and a nested turbot object. It never stores a secret, as Guardrails returns none.
//   - It fails on request: failOn makes every call to an operation answer with an error, and remove deletes an
//     object behind the provider's back.
//
// A test that needs an answer of its own fully scripted gives the server a hook (answerBy), which sees each request
// first, or a fixed body (answerWith) for every request. The SAML and Guardrails tests use that, so there is one fake and not a family of them.
type fakeGuardrails struct {
	t      *testing.T
	server *httptest.Server

	mu      sync.Mutex
	calls   []fakeCall
	objects map[string]map[string]interface{}
	akas    map[string]string
	errs    map[string]string
	nextID  int

	// What the resource tests set up beyond objects: the versions of each mod in the registry (key org/mod), how many
	// reads still see an installed mod's old build, and how the attachment lists misbehave.
	modVersions     map[string][]string
	staleReads      int
	staleBuildReads map[string]int
	builds          int
	attachmentsLost int // attach writes that are answered and dropped
	detachesLost    int // detach writes that are answered and dropped
	attachmentLag   int // reads that still see an attachment list as it was before a write
	hiddenLists     map[string]hiddenList

	// answer is consulted before the built-in behaviour. It returns the whole response body and true to take over.
	answer func(fakeCall) (string, bool)
}

// fakeCall is one request the fake received.
type fakeCall struct {
	Op        string // the root field: createResource, deleteGrant, resource, ...
	Mutation  bool
	Query     string
	Variables map[string]interface{}
}

func newFakeGuardrails(t *testing.T) *fakeGuardrails {
	t.Helper()
	f := &fakeGuardrails{
		t:       t,
		objects: map[string]map[string]interface{}{},
		akas:    map[string]string{},
		errs:    map[string]string{},
		nextID:  7000,

		modVersions:     map[string][]string{},
		staleBuildReads: map[string]int{},
		hiddenLists:     map[string]hiddenList{},
	}
	f.server = httptest.NewServer(schemacheck.Handler(t, http.HandlerFunc(f.serve)))
	t.Cleanup(f.server.Close)
	return f
}

// client is an API client that talks to the fake.
func (f *fakeGuardrails) client() *apiClient.Client {
	return &apiClient.Client{Graphql: graphql.NewClient(f.server.URL + "/graphql")}
}

// answerWith makes the fake answer every request with body, whatever it asks.
func (f *fakeGuardrails) answerWith(body string) *fakeGuardrails {
	return f.answerBy(func(fakeCall) (string, bool) { return body, true })
}

// answerBy gives the fake a hook that sees each request first. It runs with no lock held.
func (f *fakeGuardrails) answerBy(hook func(fakeCall) (string, bool)) *fakeGuardrails {
	f.answer = hook
	return f
}

// The root field of a document, with its alias when it has one: `resource: createResource(input: $input)`.
var fakeRootField = regexp.MustCompile(`(?:(\w+)\s*:\s*)?(\w+)\(\s*(?:input|id|filter)\s*:\s*\$\w+\s*\)`)

func (f *fakeGuardrails) serve(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Query     string                 `json:"query"`
		Variables map[string]interface{} `json:"variables"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		f.t.Errorf("fake Guardrails: decoding a request: %s", err)
	}
	call := fakeCall{
		Mutation:  strings.HasPrefix(strings.TrimSpace(request.Query), "mutation"),
		Query:     request.Query,
		Variables: request.Variables,
	}
	if m := fakeRootField.FindStringSubmatch(request.Query); m != nil {
		call.Op = m[2]
	} else if root, _ := fakeSelection(request.Query); root != nil {
		// A document whose root field takes more than one argument, or an inline one (deleteWatch(input: {id: $id})).
		call.Op = root.name
	}
	f.mu.Lock()
	f.calls = append(f.calls, call)
	hook := f.answer
	f.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	if hook != nil {
		if body, ok := hook(call); ok {
			fmt.Fprint(w, body)
			return
		}
	}
	f.mu.Lock()
	data, failure := f.handle(call)
	f.mu.Unlock()
	if failure != "" {
		body, _ := json.Marshal(map[string]interface{}{"data": nil, "errors": []interface{}{map[string]interface{}{"message": failure}}})
		w.Write(body)
		return
	}
	body, err := json.Marshal(map[string]interface{}{"data": data})
	if err != nil {
		f.t.Errorf("fake Guardrails: encoding a response: %s", err)
	}
	w.Write(body)
}

const fakeNotFound = "Not Found: Resource not found or not accessible"

// handle answers one request from the stored objects. The caller holds f.mu.
func (f *fakeGuardrails) handle(call fakeCall) (map[string]interface{}, string) {
	if message, failing := f.errs[call.Op]; failing {
		return nil, message
	}
	root, kids := fakeSelection(call.Query)
	if root == nil {
		return nil, "fake Guardrails: cannot read the document"
	}
	alias := root.alias
	if alias == "" {
		alias = root.name
	}
	if refusal := f.refusesIdentityWrite(call); refusal != "" {
		return nil, refusal
	}
	if data, failure, handled := f.handleMore(call, root, alias); handled {
		return data, failure
	}
	var obj map[string]interface{}
	switch {
	case !call.Mutation:
		id := f.resolve(fmt.Sprint(call.Variables["id"]))
		if obj = f.objects[id]; obj == nil {
			if strings.Contains(call.Query, "RETURN_NULL") {
				// notFound: RETURN_NULL answers a missing object with null and no error.
				return map[string]interface{}{alias: nil}, ""
			}
			return nil, fakeNotFound
		}
	case fakeDeletes[call.Op]:
		input, _ := call.Variables["input"].(map[string]interface{})
		key := input["id"]
		if key == nil {
			key = call.Variables["id"] // deleteWatch(input: {id: $id})
		}
		if call.Op == "deactivateGrant" {
			key = input["activation"]
		}
		id := f.resolve(fmt.Sprint(key))
		if obj = f.objects[id]; obj == nil {
			return nil, fakeNotFound
		}
		delete(f.objects, id)
	case call.Op == "createProfile" && f.profileIn(call) != "":
		// A directory that holds the profile id already has that profile: it is updated, and made Active.
		obj = f.store(call, f.profileIn(call))
	case strings.HasPrefix(call.Op, "create"), call.Op == "activateGrant":
		obj = f.store(call, "")
	case strings.HasPrefix(call.Op, "update"), call.Op == "putResource":
		input, _ := call.Variables["input"].(map[string]interface{})
		id := f.resolve(fmt.Sprint(input["id"]))
		if f.objects[id] == nil {
			return nil, fakeNotFound
		}
		obj = f.store(call, id)
	default:
		return nil, "fake Guardrails: no answer for " + call.Op
	}
	return map[string]interface{}{alias: fakeProject(obj, kids)}, ""
}

// fakeDeletes are the mutations that remove the object they name.
var fakeDeletes = map[string]bool{
	"deleteResource": true, "deleteGrant": true, "deactivateGrant": true, "deleteSmartFolder": true, "deleteWatch": true,
	"deleteTypedFilter": true, "deletePolicySetting": true,
	"deleteProfile": true, "deleteGoogleDirectory": true, "deleteLdapDirectory": true, "deleteLocalDirectory": true,
	"deleteSamlDirectory": true, "deleteTurbotDirectory": true,
}

// fakeSecretInputs are the arguments Guardrails stores as secrets and never returns.
var fakeSecretInputs = map[string]bool{"password": true, "clientSecret": true, "signaturePrivateKey": true}

// fakeComputedType is the directory type Guardrails sets on a directory it creates.
var fakeComputedType = map[string]string{
	"createGoogleDirectory": "google",
	"createLdapDirectory":   "ldap",
	"createLocalDirectory":  "local",
	"createSamlDirectory":   "saml",
	"createTurbotDirectory": "turbot",
}

// fakeMergesTags are the updates that merge the tags they send into the stored ones, as Guardrails does for a directory,
// a folder, a resource and a file: a tag sent as null is removed, and one left out stays. A write that is not here
// replaces them, as the update of a smart folder and a policy pack does.
var fakeMergesTags = map[string]bool{
	"updateGoogleDirectory": true,
	"updateLdapDirectory":   true,
	"updateLocalDirectory":  true,
	"updateSamlDirectory":   true,
	"updateTurbotDirectory": true,
	"updateResource":        true,
	"putResource":           true,
}

// fakeKeepsWhenEmpty are the arguments an update ignores when it sends an empty value (null or ""): Guardrails keeps
// what it holds, and the next read brings it back. They are the arguments the provider refuses to have removed, so that
// the fake would show a removal that was sent anyway going nowhere. An argument that is not here is cleared by "" or null.
var fakeKeepsWhenEmpty = map[string]map[string]bool{
	"updateGoogleDirectory": {"description": true, "hostedDomain": true},
	"updateLocalDirectory":  {"description": true},
	"updateTurbotDirectory": {"description": true},
	"updateSamlDirectory":   {"description": true, "issuer": true, "profileGroupsAttribute": true},
	"updateLdapDirectory": {
		"description": true, "tlsServerCertificate": true, "connectivityTestFilter": true, "disabledGroupFilter": true,
		"disabledUserFilter": true, "groupMemberOfAttribute": true, "groupMembershipAttribute": true, "groupObjectFilter": true,
		"groupSearchFilter": true, "userCanonicalNameAttribute": true, "userDisplayNameAttribute": true, "userEmailAttribute": true,
		"userFamilyNameAttribute": true, "userGivenNameAttribute": true, "userMatchFilter": true, "userObjectFilter": true,
		"userSearchFilter": true,
	},
	"updateSmartFolder": {"description": true},
	"updateProfile":     {"picture": true},
}

// fakeKeepsWhenEmptyInData are the same for the data a resource of this type holds: a local directory user keeps its
// names and picture when an update sends them empty.
var fakeKeepsWhenEmptyInData = map[string]map[string]bool{
	"tmod:@turbot/turbot-iam#/resource/types/localDirectoryUser": {"givenName": true, "middleName": true, "familyName": true, "picture": true},
}

// fakeIsEmpty is whether a value sent is null or an empty string.
func fakeIsEmpty(value interface{}) bool {
	if value == nil {
		return true
	}
	s, ok := value.(string)
	return ok && s == ""
}

// fakeStoredAs is the name Guardrails stores an input under when it differs from the input's own: the Google client
// id goes in as clientId and is stored as clientID, which is what the provider's read asks for.
var fakeStoredAs = map[string]map[string]string{
	"createGoogleDirectory": {"clientId": "clientID"},
	"updateGoogleDirectory": {"clientId": "clientID"},
}

// store creates the object a write describes, or with an id merges the write into the stored one. The caller holds f.mu.
func (f *fakeGuardrails) store(call fakeCall, id string) map[string]interface{} {
	input, _ := call.Variables["input"].(map[string]interface{})
	var obj map[string]interface{}
	if id == "" {
		id = f.newID()
		obj = map[string]interface{}{"turbot": map[string]interface{}{"id": id, "resourceTypeId": lifecycleTypeObjectID}}
		if directoryType, ok := fakeComputedType[call.Op]; ok {
			obj["directoryType"] = directoryType
		}
		f.objects[id] = obj
	} else {
		obj = f.objects[id]
	}
	meta := obj["turbot"].(map[string]interface{})
	if call.Op == "putResource" {
		// A put replaces the data: what the input does not carry is gone.
		for key := range obj {
			if key != "turbot" && key != "type" {
				delete(obj, key)
			}
		}
	}
	if f.storeSpecial(call, obj, meta, input) {
		return obj
	}
	switch call.Op {
	case "createGrant":
		// A grant names its identity, resource, permission type and level by aka, and Guardrails keeps their ids.
		meta["profileId"] = f.resolve(fmt.Sprint(input["identity"]))
		meta["resourceId"] = f.resolve(fmt.Sprint(input["resource"]))
		obj["permissionTypeId"] = f.resolve(fmt.Sprint(input["type"]))
		obj["permissionLevelId"] = f.resolve(fmt.Sprint(input["level"]))
		return obj
	case "activateGrant":
		meta["grantId"] = f.resolve(fmt.Sprint(input["grant"]))
		meta["resourceId"] = f.resolve(fmt.Sprint(input["resource"]))
		return obj
	}
	for key, value := range input {
		if fakeKeepsWhenEmpty[call.Op][key] && fakeIsEmpty(value) {
			continue
		}
		switch {
		case key == "id" || fakeSecretInputs[key]:
		case key == "type":
			obj["type"] = map[string]interface{}{"uri": value}
		case key == "parent":
			meta["parentId"] = f.resolve(fmt.Sprint(value))
		case key == "tags" && fakeMergesTags[call.Op]:
			// An update merges tags into the ones the directory holds, and a key sent as null is removed.
			tags, _ := meta["tags"].(map[string]interface{})
			if tags == nil {
				tags = map[string]interface{}{}
			}
			fakeMerge(tags, value)
			meta["tags"] = tags
		case key == "tags" || key == "akas":
			meta[key] = value
		case key == "metadata":
			// What Guardrails keeps as the resource's own metadata: turbot.custom. A null removes a key.
			custom, _ := meta["custom"].(map[string]interface{})
			if custom == nil {
				custom = map[string]interface{}{}
			}
			fakeMerge(custom, value)
			meta["custom"] = custom
		case key == "data":
			fakeMerge(obj, fakeWithoutEmpty(fakeTypeURI(obj), value))
		default:
			if stored, ok := fakeStoredAs[call.Op][key]; ok {
				key = stored
			}
			obj[key] = value
		}
	}
	return obj
}

// fakeTypeURI is the type a stored object holds.
func fakeTypeURI(obj map[string]interface{}) string {
	t, _ := obj["type"].(map[string]interface{})
	uri, _ := t["uri"].(string)
	return uri
}

// fakeWithoutEmpty is the data of a write without the keys Guardrails ignores when they are empty for this type.
func fakeWithoutEmpty(typeURI string, data interface{}) interface{} {
	keep := fakeKeepsWhenEmptyInData[typeURI]
	m, ok := data.(map[string]interface{})
	if !ok || len(keep) == 0 {
		return data
	}
	out := map[string]interface{}{}
	for key, value := range m {
		if !(keep[key] && fakeIsEmpty(value)) {
			out[key] = value
		}
	}
	return out
}

func (f *fakeGuardrails) newID() string {
	f.nextID++
	return fmt.Sprint(f.nextID)
}

// resolve turns an aka into the id it names. What it does not know it returns as it was given.
func (f *fakeGuardrails) resolve(idOrAka string) string {
	if _, ok := f.objects[idOrAka]; ok {
		return idOrAka
	}
	if id, ok := f.akas[idOrAka]; ok {
		return id
	}
	return idOrAka
}

// add stores an object as it is, and indexes its akas. The id is its turbot.id.
func (f *fakeGuardrails) add(obj map[string]interface{}) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	meta, _ := obj["turbot"].(map[string]interface{})
	id, _ := meta["id"].(string)
	if id == "" {
		f.t.Fatalf("fake Guardrails: add an object with a turbot.id: %#v", obj)
	}
	f.objects[id] = obj
	if akas, ok := meta["akas"].([]interface{}); ok {
		for _, aka := range akas {
			f.akas[fmt.Sprint(aka)] = id
		}
	}
	return id
}

// remove deletes an object as a person would in the console, behind the provider's back.
func (f *fakeGuardrails) remove(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id = f.resolve(id)
	if _, ok := f.objects[id]; !ok {
		f.t.Fatalf("fake Guardrails: remove %s: no such object", id)
	}
	delete(f.objects, id)
}

// failOn makes every call to the operation fail with a GraphQL error of this message, until healOp.
func (f *fakeGuardrails) failOn(op, message string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.errs[op] = message
}

func (f *fakeGuardrails) healOp(op string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.errs, op)
}

// object is a copy of a stored object, or nil.
func (f *fakeGuardrails) object(id string) map[string]interface{} {
	f.mu.Lock()
	defer f.mu.Unlock()
	obj := f.objects[f.resolve(id)]
	if obj == nil {
		return nil
	}
	var copied map[string]interface{}
	raw, _ := json.Marshal(obj)
	_ = json.Unmarshal(raw, &copied)
	return copied
}

// has reports whether the object exists.
func (f *fakeGuardrails) has(id string) bool { return f.object(id) != nil }

// ids lists the ids of the stored objects.
func (f *fakeGuardrails) ids() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var ids []string
	for id := range f.objects {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// recorded is every request received so far.
func (f *fakeGuardrails) recorded() []fakeCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]fakeCall(nil), f.calls...)
}

// ops is the operation of each write received, in order. Reads are left out.
func (f *fakeGuardrails) ops() []string {
	var ops []string
	for _, call := range f.recorded() {
		if call.Mutation {
			ops = append(ops, call.Op)
		}
	}
	return ops
}

// callsTo is each request to one operation, in order.
func (f *fakeGuardrails) callsTo(op string) []fakeCall {
	var calls []fakeCall
	for _, call := range f.recorded() {
		if call.Op == op {
			calls = append(calls, call)
		}
	}
	return calls
}

// input is the input variable of the last call to op, or nil when there was none.
func (f *fakeGuardrails) input(op string) map[string]interface{} {
	calls := f.callsTo(op)
	if len(calls) == 0 {
		return nil
	}
	input, _ := calls[len(calls)-1].Variables["input"].(map[string]interface{})
	return input
}

// forget drops what has been recorded, and keeps the objects.
func (f *fakeGuardrails) forget() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = nil
}

// jsonEqual compares two values as the JSON the server would see.
func jsonEqual(a, b interface{}) bool {
	var x, y interface{}
	rawA, _ := json.Marshal(a)
	rawB, _ := json.Marshal(b)
	_ = json.Unmarshal(rawA, &x)
	_ = json.Unmarshal(rawB, &y)
	return reflect.DeepEqual(x, y)
}

func prettyJSON(v interface{}) string {
	raw, _ := json.MarshalIndent(v, "", "  ")
	return string(raw)
}

// A field of a GraphQL selection: an optional alias, a name, the path of a get(path: "...") and the fields under it.
type fakeField struct {
	alias, name, path string
	kids              []*fakeField
}

var fakePath = regexp.MustCompile(`path\s*:\s*"([^"]*)"`)

// fakeSelection reads the selection of a GraphQL document: its one root field, and the fields under it. It reads only
// what the provider's own documents use: fields, aliases, get(path: "...") and nested selections.
func fakeSelection(query string) (*fakeField, []*fakeField) {
	open := strings.Index(query, "{")
	if open < 0 {
		return nil, nil
	}
	pos := open + 1
	fields := fakeParseFields(query, &pos)
	if len(fields) == 0 {
		return nil, nil
	}
	return fields[0], fields[0].kids
}

func fakeParseFields(s string, pos *int) []*fakeField {
	var fields []*fakeField
	skip := func() {
		for *pos < len(s) && strings.ContainsRune(" \t\r\n,", rune(s[*pos])) {
			*pos++
		}
	}
	name := func() string {
		start := *pos
		for *pos < len(s) && (s[*pos] == '_' || s[*pos] >= '0' && s[*pos] <= '9' || s[*pos] >= 'a' && s[*pos] <= 'z' || s[*pos] >= 'A' && s[*pos] <= 'Z') {
			*pos++
		}
		return s[start:*pos]
	}
	for {
		skip()
		if *pos >= len(s) {
			return fields
		}
		if s[*pos] == '}' {
			*pos++
			return fields
		}
		field := &fakeField{name: name()}
		if field.name == "" {
			*pos++ // a character this reader does not use
			continue
		}
		skip()
		if *pos < len(s) && s[*pos] == ':' {
			*pos++
			skip()
			field.alias, field.name = field.name, name()
			skip()
		}
		if *pos < len(s) && s[*pos] == '(' {
			depth, inString, start := 0, false, *pos
			for ; *pos < len(s); *pos++ {
				switch {
				case s[*pos] == '"':
					inString = !inString
				case inString:
				case s[*pos] == '(':
					depth++
				case s[*pos] == ')':
					depth--
				}
				if depth == 0 && !inString {
					*pos++
					break
				}
			}
			if m := fakePath.FindStringSubmatch(s[start:*pos]); m != nil {
				field.path = m[1]
			}
			skip()
		}
		if *pos < len(s) && s[*pos] == '{' {
			*pos++
			field.kids = fakeParseFields(s, pos)
		}
		fields = append(fields, field)
	}
}

// fakeProject gives the fields a selection asks for, taken from the object.
func fakeProject(obj map[string]interface{}, kids []*fakeField) map[string]interface{} {
	out := map[string]interface{}{}
	for _, kid := range kids {
		key := kid.alias
		if key == "" {
			key = kid.name
		}
		switch {
		case kid.name == "get":
			out[key] = fakeLookup(obj, kid.path)
		case kid.name == "data" && len(kid.kids) == 0:
			// The whole data of a resource: everything but the metadata and the type.
			data := map[string]interface{}{}
			for key, value := range obj {
				if key != "turbot" && key != "type" {
					data[key] = value
				}
			}
			out[key] = data
		case len(kid.kids) > 0:
			if sub, ok := obj[kid.name].(map[string]interface{}); ok {
				out[key] = fakeProject(sub, kid.kids)
			} else {
				out[key] = nil
			}
		default:
			out[key] = obj[kid.name]
		}
	}
	return out
}

func fakeLookup(obj map[string]interface{}, path string) interface{} {
	value, _ := fakeLookupOK(obj, path)
	return value
}

// fakeLookupOK is fakeLookup that also says whether every step of the path was there, so a key sent as null can be told
// from a key not sent.
func fakeLookupOK(obj map[string]interface{}, path string) (interface{}, bool) {
	var current interface{} = obj
	for _, part := range strings.Split(path, ".") {
		if list, ok := current.([]interface{}); ok {
			index, err := strconv.Atoi(part)
			if err != nil || index < 0 || index >= len(list) {
				return nil, false
			}
			current = list[index]
			continue
		}
		m, ok := current.(map[string]interface{})
		if !ok {
			return nil, false
		}
		if _, there := m[part]; !there {
			return nil, false
		}
		current = m[part]
	}
	return current, true
}
