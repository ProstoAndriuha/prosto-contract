// Package sqladapter reads table contracts from SQL DDL CREATE TABLE statements.
package sqladapter

import (
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/ProstoAndriuha/prosto-contract/pkg/contract"
)

// Adapter implements contract.Adapter for SQL DDL files.
type Adapter struct{}

// New creates a SQL DDL schema adapter.
func New() *Adapter { return &Adapter{} }

// Name returns the adapter identifier.
func (a *Adapter) Name() string { return "sql" }

// Kind returns KindSchema because DDL declares which rows a table accepts.
func (a *Adapter) Kind() contract.Kind { return contract.KindSchema }

// Extensions returns supported file extensions.
func (a *Adapter) Extensions() []string { return []string{".sql"} }

// Parse reads the CREATE TABLE statements of a DDL file. Each table becomes an
// object under the root and each column a property of its table.
func (a *Adapter) Parse(r io.Reader, limits contract.ParseLimits) (*contract.Document, error) {
	limits = contract.NormalizeLimits(limits)
	data, err := contract.ReadLimited(r, limits.MaxBytes)
	if err != nil {
		return nil, err
	}
	if !utf8.Valid(data) {
		return nil, errors.New("sql input is not valid UTF-8")
	}
	statements, err := splitStatements(string(data))
	if err != nil {
		return nil, fmt.Errorf("parse sql: %w", err)
	}

	b := &builder{
		limits: limits,
		root: &contract.Node{
			Path:       "/",
			Types:      []contract.ValueType{contract.TypeObject},
			Properties: map[string]*contract.Node{},
		},
		tables: map[string]*table{},
	}
	if err := b.count(1); err != nil {
		return nil, err
	}
	for _, stmt := range statements {
		switch {
		case len(stmt) > 0 && stmt[0].keyword("create"):
			err = b.createTable(stmt)
		case len(stmt) > 0 && stmt[0].keyword("alter"):
			b.alterTable(stmt)
		}
		if err != nil {
			return nil, err
		}
	}
	if len(b.tables) == 0 {
		return nil, errors.New("sql input has no CREATE TABLE statements")
	}
	for _, t := range b.tables {
		t.finish()
	}

	return &contract.Document{
		Format: a.Name(),
		Kind:   a.Kind(),
		Root:   b.root,
	}, nil
}

type builder struct {
	limits contract.ParseLimits
	root   *contract.Node
	tables map[string]*table
	nodes  int
}

func (b *builder) count(n int) error {
	b.nodes += n
	if b.nodes > b.limits.MaxNodes {
		return fmt.Errorf("sql node count exceeds limit of %d", b.limits.MaxNodes)
	}
	return nil
}

type table struct {
	node    *contract.Node
	columns map[string]*column
}

type column struct {
	node       *contract.Node
	notNull    bool
	hasDefault bool
}

// finish derives nullability and required columns once every statement that
// can add a primary key or a default has been read.
func (t *table) finish() {
	for name, col := range t.columns {
		col.node.Nullable = !col.notNull
		if col.notNull && !col.hasDefault {
			t.node.Required[name] = true
		}
	}
}

// createTable reads CREATE [TEMPORARY|UNLOGGED|...] TABLE [IF NOT EXISTS] name (...).
// Other CREATE statements and tables without a column list are skipped.
func (b *builder) createTable(stmt []token) error {
	i := 1
	for i < len(stmt) && isTableModifier(stmt[i]) {
		i++
	}
	if i >= len(stmt) || !stmt[i].keyword("table") {
		return nil
	}
	i++
	if i+2 < len(stmt) && stmt[i].keyword("if") && stmt[i+1].keyword("not") && stmt[i+2].keyword("exists") {
		i += 3
	}
	name, next, ok := qualifiedName(stmt, i)
	if !ok {
		return errors.New("CREATE TABLE is missing a table name")
	}
	i = next
	if i >= len(stmt) || !stmt[i].punct("(") {
		return nil // CREATE TABLE ... AS SELECT, PARTITION OF, OF type
	}
	end := matchingParen(stmt, i)
	if end < 0 {
		return fmt.Errorf("table %q has an unclosed column list", name)
	}
	if _, exists := b.tables[name]; exists {
		return fmt.Errorf("table %q is defined more than once", name)
	}
	if b.limits.MaxDepth < 3 {
		return fmt.Errorf("sql nesting depth exceeds limit of %d", b.limits.MaxDepth)
	}
	if err := b.count(1); err != nil {
		return err
	}

	t := &table{
		node: &contract.Node{
			Path:       contract.JoinPointer("/", name),
			Name:       name,
			Types:      []contract.ValueType{contract.TypeObject},
			Properties: map[string]*contract.Node{},
			Required:   map[string]bool{},
		},
		columns: map[string]*column{},
	}
	var primaryKey []string
	for _, def := range splitTopLevel(stmt[i+1 : end]) {
		if len(def) == 0 {
			return fmt.Errorf("table %q has an empty column definition", name)
		}
		if isTableConstraint(def[0]) {
			primaryKey = append(primaryKey, primaryKeyColumns(def)...)
			continue
		}
		if err := b.addColumn(t, def); err != nil {
			return err
		}
	}
	for _, colName := range primaryKey {
		if col, ok := t.columns[colName]; ok {
			col.notNull = true
		}
	}
	b.tables[name] = t
	b.root.Properties[name] = t.node
	return nil
}

func (b *builder) addColumn(t *table, def []token) error {
	if def[0].kind != tokenIdent && def[0].kind != tokenQuotedIdent {
		return fmt.Errorf("table %q has a column definition that does not start with a name", t.node.Name)
	}
	name := identifier(def[0])
	if name == "" {
		return fmt.Errorf("table %q has a column with an empty name", t.node.Name)
	}
	if _, exists := t.columns[name]; exists {
		return fmt.Errorf("table %q defines column %q more than once", t.node.Name, name)
	}
	ct, rest, err := parseColumnType(def[1:])
	if err != nil {
		return fmt.Errorf("table %q column %q: %w", t.node.Name, name, err)
	}
	if b.limits.MaxDepth < 3+ct.dims {
		return fmt.Errorf("sql nesting depth exceeds limit of %d", b.limits.MaxDepth)
	}
	if err := b.count(1 + ct.dims); err != nil {
		return err
	}

	path := contract.JoinPointer(t.node.Path, name)
	node := ct.node(path, name)
	col := &column{node: node, notNull: ct.serial, hasDefault: ct.serial}
	readColumnConstraints(rest, col)
	t.columns[name] = col
	t.node.Properties[name] = node
	return nil
}

// alterTable applies the ALTER TABLE forms that pg_dump uses to attach column
// defaults and identities after the table is created. Other forms are ignored.
func (b *builder) alterTable(stmt []token) {
	i := 1
	if i >= len(stmt) || !stmt[i].keyword("table") {
		return
	}
	i++
	if i+1 < len(stmt) && stmt[i].keyword("if") && stmt[i+1].keyword("exists") {
		i += 2
	}
	if i < len(stmt) && stmt[i].keyword("only") {
		i++
	}
	name, next, ok := qualifiedName(stmt, i)
	if !ok {
		return
	}
	t, ok := b.tables[name]
	if !ok {
		return
	}
	for _, action := range splitTopLevel(stmt[next:]) {
		j := 0
		if j >= len(action) || !action[j].keyword("alter") {
			continue
		}
		j++
		if j < len(action) && action[j].keyword("column") {
			j++
		}
		if j >= len(action) {
			continue
		}
		col, ok := t.columns[identifier(action[j])]
		if !ok {
			continue
		}
		rest := action[j+1:]
		switch {
		case len(rest) >= 2 && rest[0].keyword("set") && rest[1].keyword("default"):
			col.hasDefault = true
		case len(rest) >= 2 && rest[0].keyword("drop") && rest[1].keyword("default"):
			col.hasDefault = false
		case len(rest) >= 2 && rest[0].keyword("add") && rest[1].keyword("generated"):
			col.hasDefault = true
		case len(rest) >= 3 && rest[0].keyword("set") && rest[1].keyword("not") && rest[2].keyword("null"):
			col.notNull = true
		case len(rest) >= 3 && rest[0].keyword("drop") && rest[1].keyword("not") && rest[2].keyword("null"):
			col.notNull = false
		}
	}
}

// readColumnConstraints reads NOT NULL, PRIMARY KEY and the clauses that give
// a column a value when an INSERT leaves it out.
func readColumnConstraints(rest []token, col *column) {
	for k := 0; k < len(rest); k++ {
		tok := rest[k]
		if tok.punct("(") {
			if end := matchingParen(rest, k); end > k {
				k = end
			}
			continue
		}
		switch {
		case tok.keyword("not") && k+1 < len(rest) && rest[k+1].keyword("null"):
			col.notNull = true
			k++
		case tok.keyword("primary") && k+1 < len(rest) && rest[k+1].keyword("key"):
			col.notNull = true
			k++
		case tok.keyword("default"), tok.keyword("generated"), tok.keyword("as"),
			tok.keyword("auto_increment"), tok.keyword("autoincrement"), tok.keyword("identity"):
			col.hasDefault = true
		}
	}
}

type columnType struct {
	types       []contract.ValueType
	constraints contract.Constraints
	dims        int
	serial      bool
}

// node builds the column node, wrapping it in one array level per dimension.
func (ct columnType) node(path, name string) *contract.Node {
	elem := &contract.Node{Types: ct.types, Constraints: ct.constraints}
	if ct.dims == 0 {
		elem.Path, elem.Name = path, name
		return elem
	}
	top := &contract.Node{Path: path, Name: name, Types: []contract.ValueType{contract.TypeArray}}
	cur := top
	for d := 1; d <= ct.dims; d++ {
		itemsPath := cur.Path + "[]"
		if d == ct.dims {
			elem.Path, elem.Name = itemsPath, "[]"
			cur.Items = elem
			break
		}
		next := &contract.Node{Path: itemsPath, Name: "[]", Types: []contract.ValueType{contract.TypeArray}}
		cur.Items = next
		cur = next
	}
	return top
}

// parseColumnType reads a data type such as VARCHAR(40), DOUBLE PRECISION,
// TIMESTAMP(3) WITH TIME ZONE, INT UNSIGNED or TEXT[] and returns the tokens
// that follow it.
func parseColumnType(toks []token) (columnType, []token, error) {
	if len(toks) == 0 || (toks[0].kind != tokenIdent && toks[0].kind != tokenQuotedIdent) {
		return columnType{}, nil, errors.New("missing data type")
	}
	base := strings.ToLower(toks[0].text)
	i := 1
	for i+1 < len(toks) && toks[i].punct(".") && (toks[i+1].kind == tokenIdent || toks[i+1].kind == tokenQuotedIdent) {
		base += "." + strings.ToLower(toks[i+1].text)
		i += 2
	}
	if i < len(toks) && toks[0].kind == tokenIdent {
		switch {
		case base == "double" && toks[i].keyword("precision"):
			base = "double precision"
			i++
		case (base == "character" || base == "char" || base == "bit") && toks[i].keyword("varying"):
			base += " varying"
			i++
		}
	}

	var args []token
	if i < len(toks) && toks[i].punct("(") {
		end := matchingParen(toks, i)
		if end < 0 {
			return columnType{}, nil, errors.New("unclosed type arguments")
		}
		for _, arg := range splitTopLevel(toks[i+1 : end]) {
			if len(arg) == 1 {
				args = append(args, arg[0])
			}
		}
		i = end + 1
	}
	if i+2 < len(toks) && (toks[i].keyword("with") || toks[i].keyword("without")) &&
		toks[i+1].keyword("time") && toks[i+2].keyword("zone") {
		i += 3
	}
	unsigned := false
	for i < len(toks) && (toks[i].keyword("unsigned") || toks[i].keyword("signed") || toks[i].keyword("zerofill")) {
		unsigned = unsigned || toks[i].keyword("unsigned")
		i++
	}

	ct := mapType(base, args, unsigned)
	for i < len(toks) {
		switch {
		case toks[i].punct("["):
			end := i + 1
			for end < len(toks) && !toks[end].punct("]") {
				end++
			}
			if end >= len(toks) {
				return columnType{}, nil, errors.New("unclosed array bounds")
			}
			ct.dims++
			i = end + 1
			continue
		case toks[i].keyword("array"):
			ct.dims++
			i++
			continue
		}
		break
	}
	return ct, toks[i:], nil
}

var integerRanges = map[string][2]float64{
	"tinyint":     {math.MinInt8, math.MaxInt8},
	"smallint":    {math.MinInt16, math.MaxInt16},
	"int2":        {math.MinInt16, math.MaxInt16},
	"smallserial": {math.MinInt16, math.MaxInt16},
	"serial2":     {math.MinInt16, math.MaxInt16},
	"mediumint":   {-1 << 23, 1<<23 - 1},
	"int":         {math.MinInt32, math.MaxInt32},
	"integer":     {math.MinInt32, math.MaxInt32},
	"int4":        {math.MinInt32, math.MaxInt32},
	"serial":      {math.MinInt32, math.MaxInt32},
	"serial4":     {math.MinInt32, math.MaxInt32},
	"bigint":      {math.MinInt64, math.MaxInt64},
	"int8":        {math.MinInt64, math.MaxInt64},
	"bigserial":   {math.MinInt64, math.MaxInt64},
	"serial8":     {math.MinInt64, math.MaxInt64},
}

var stringFormats = map[string]string{
	"uuid":             "uuid",
	"uniqueidentifier": "uuid",
	"date":             "date",
	"time":             "time",
	"timetz":           "time",
	"timestamp":        "date-time",
	"timestamptz":      "date-time",
	"datetime":         "date-time",
	"datetime2":        "date-time",
	"smalldatetime":    "date-time",
	"datetimeoffset":   "date-time",
	"interval":         "duration",
	"bytea":            "binary",
	"blob":             "binary",
	"tinyblob":         "binary",
	"mediumblob":       "binary",
	"longblob":         "binary",
	"binary":           "binary",
	"varbinary":        "binary",
	"inet":             "inet",
	"cidr":             "cidr",
	"macaddr":          "macaddr",
	"xml":              "xml",
}

func mapType(base string, args []token, unsigned bool) columnType {
	var ct columnType
	if r, ok := integerRanges[base]; ok {
		lo, hi := r[0], r[1]
		if unsigned {
			lo, hi = 0, 2*hi+1
		}
		ct.types = []contract.ValueType{contract.TypeInteger}
		ct.constraints.Minimum, ct.constraints.Maximum = &lo, &hi
		ct.serial = strings.Contains(base, "serial")
		return ct
	}

	switch base {
	case "numeric", "decimal", "dec", "number":
		ct.types = []contract.ValueType{contract.TypeNumber}
		if len(args) > 0 {
			precision, err := strconv.Atoi(args[0].text)
			scale := 0
			if err == nil && len(args) > 1 {
				scale, err = strconv.Atoi(args[1].text)
			}
			if err == nil && precision > 0 && precision <= 1000 && scale >= -1000 && scale <= 1000 {
				bound := math.Pow10(precision - scale)
				lo := -bound
				ct.constraints.ExclusiveMaximum = &bound
				ct.constraints.ExclusiveMinimum = &lo
			}
		}
		if unsigned {
			zero := 0.0
			ct.constraints.Minimum = &zero
		}
		return ct
	case "real", "float", "float4", "float8", "double", "double precision", "money", "smallmoney":
		ct.types = []contract.ValueType{contract.TypeNumber}
		if unsigned {
			zero := 0.0
			ct.constraints.Minimum = &zero
		}
		return ct
	case "boolean", "bool":
		ct.types = []contract.ValueType{contract.TypeBoolean}
		return ct
	case "char", "character", "nchar", "varchar", "character varying", "char varying",
		"nvarchar", "varchar2", "nvarchar2":
		ct.types = []contract.ValueType{contract.TypeString}
		if n, ok := lengthArg(args); ok {
			ct.constraints.MaxLength = &n
		} else if len(args) == 0 && (base == "char" || base == "character" || base == "nchar") {
			one := 1
			ct.constraints.MaxLength = &one
		}
		return ct
	case "text", "tinytext", "mediumtext", "longtext", "clob", "nclob", "ntext", "citext", "string":
		ct.types = []contract.ValueType{contract.TypeString}
		return ct
	case "json", "jsonb":
		ct.types = []contract.ValueType{contract.TypeAny}
		return ct
	case "enum":
		ct.types = []contract.ValueType{contract.TypeString}
		for _, arg := range args {
			if arg.kind == tokenString {
				ct.constraints.Enum = append(ct.constraints.Enum, arg.text)
			}
		}
		return ct
	}

	if format, ok := stringFormats[base]; ok {
		ct.types = []contract.ValueType{contract.TypeString}
		ct.constraints.Format = &format
		if n, ok := lengthArg(args); ok && (base == "binary" || base == "varbinary") {
			ct.constraints.MaxLength = &n
		}
		return ct
	}

	// User-defined and engine-specific types accept values of their own
	// shape. The type name is kept as the format so that changing it is
	// reported.
	format := base
	ct.types = []contract.ValueType{contract.TypeAny}
	ct.constraints.Format = &format
	return ct
}

func lengthArg(args []token) (int, bool) {
	if len(args) == 0 || args[0].kind != tokenNumber {
		return 0, false
	}
	n, err := strconv.Atoi(args[0].text)
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}

// primaryKeyColumns returns the columns of a table-level PRIMARY KEY (...)
// constraint, or nil for any other table constraint.
func primaryKeyColumns(def []token) []string {
	for k := 0; k+2 < len(def); k++ {
		if def[k].keyword("primary") && def[k+1].keyword("key") && def[k+2].punct("(") {
			end := matchingParen(def, k+2)
			if end < 0 {
				return nil
			}
			var cols []string
			for _, part := range splitTopLevel(def[k+3 : end]) {
				if len(part) > 0 && (part[0].kind == tokenIdent || part[0].kind == tokenQuotedIdent) {
					cols = append(cols, identifier(part[0]))
				}
			}
			return cols
		}
	}
	return nil
}

func isTableModifier(t token) bool {
	for _, kw := range []string{"or", "replace", "global", "local", "temp", "temporary", "unlogged"} {
		if t.keyword(kw) {
			return true
		}
	}
	return false
}

func isTableConstraint(t token) bool {
	for _, kw := range []string{
		"constraint", "primary", "unique", "foreign", "check", "key", "index",
		"exclude", "like", "fulltext", "spatial", "period",
	} {
		if t.keyword(kw) {
			return true
		}
	}
	return false
}

// identifier folds unquoted names to lower case, as PostgreSQL does, and keeps
// quoted names as written.
func identifier(t token) string {
	if t.kind == tokenQuotedIdent {
		return t.text
	}
	return strings.ToLower(t.text)
}

func qualifiedName(toks []token, i int) (string, int, bool) {
	if i >= len(toks) || (toks[i].kind != tokenIdent && toks[i].kind != tokenQuotedIdent) {
		return "", i, false
	}
	parts := []string{identifier(toks[i])}
	i++
	for i+1 < len(toks) && toks[i].punct(".") && (toks[i+1].kind == tokenIdent || toks[i+1].kind == tokenQuotedIdent) {
		parts = append(parts, identifier(toks[i+1]))
		i += 2
	}
	return strings.Join(parts, "."), i, true
}

// matchingParen returns the index of the parenthesis that closes toks[open],
// or -1 when it is not closed.
func matchingParen(toks []token, open int) int {
	depth := 0
	for k := open; k < len(toks); k++ {
		switch {
		case toks[k].punct("("):
			depth++
		case toks[k].punct(")"):
			depth--
			if depth == 0 {
				return k
			}
		}
	}
	return -1
}

// splitTopLevel splits toks at commas that are not inside parentheses.
func splitTopLevel(toks []token) [][]token {
	var parts [][]token
	depth, start := 0, 0
	for k, t := range toks {
		switch {
		case t.punct("("):
			depth++
		case t.punct(")"):
			depth--
		case t.punct(",") && depth == 0:
			parts = append(parts, toks[start:k])
			start = k + 1
		}
	}
	return append(parts, toks[start:])
}
