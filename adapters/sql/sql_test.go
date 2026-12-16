package sqladapter

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ProstoAndriuha/prosto-contract/pkg/contract"
)

func parse(t *testing.T, input string) *contract.Document {
	t.Helper()
	doc, err := New().Parse(strings.NewReader(input), contract.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func col(t *testing.T, doc *contract.Document, tableName, name string) *contract.Node {
	t.Helper()
	tbl := doc.Root.Properties[tableName]
	if tbl == nil {
		t.Fatalf("table %q not found in %v", tableName, keys(doc.Root.Properties))
	}
	c := tbl.Properties[name]
	if c == nil {
		t.Fatalf("column %q not found in %v", name, keys(tbl.Properties))
	}
	return c
}

func keys(m map[string]*contract.Node) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func TestParseTablesAndColumns(t *testing.T) {
	doc := parse(t, `
-- users of the shop
CREATE TABLE IF NOT EXISTS public.Users (
    id          BIGSERIAL PRIMARY KEY,
    "Email"     VARCHAR(255) NOT NULL UNIQUE,
    nickname    varchar(40),
    country     CHAR(2) NOT NULL DEFAULT 'TR',
    balance     NUMERIC(10, 2) NOT NULL,
    score       double precision,
    active      boolean NOT NULL DEFAULT true,
    created_at  timestamp(3) with time zone NOT NULL DEFAULT now(),
    tags        text[],
    profile     jsonb,
    CONSTRAINT users_country_check CHECK (country <> '')
);
/* orders */ create unlogged table orders (
    user_id integer not null references public.users (id),
    line    smallint unsigned not null,
    note    text,
    primary key (user_id, line)
);`)

	if doc.Format != "sql" || doc.Kind != contract.KindSchema || doc.Root.Path != "/" {
		t.Fatalf("unexpected document: %+v", doc)
	}
	if got := keys(doc.Root.Properties); !slices.Equal(got, []string{"orders", "public.users"}) {
		t.Fatalf("tables = %v", got)
	}
	users := doc.Root.Properties["public.users"]
	if users.Path != "/public.users" || !slices.Equal(users.Types, []contract.ValueType{contract.TypeObject}) {
		t.Fatalf("users table = %+v", users)
	}
	wantRequired := map[string]bool{"Email": true, "balance": true}
	if !reflect.DeepEqual(users.Required, wantRequired) {
		t.Errorf("users required = %v, want %v", users.Required, wantRequired)
	}
	orders := doc.Root.Properties["orders"]
	if want := map[string]bool{"user_id": true, "line": true}; !reflect.DeepEqual(orders.Required, want) {
		t.Errorf("orders required = %v, want %v", orders.Required, want)
	}

	id := col(t, doc, "public.users", "id")
	if id.Nullable || id.Path != "/public.users/id" || *id.Constraints.Maximum != 9223372036854775807 {
		t.Errorf("id = %+v", id)
	}
	email := col(t, doc, "public.users", "Email")
	if email.Nullable || *email.Constraints.MaxLength != 255 || email.Types[0] != contract.TypeString {
		t.Errorf("Email = %+v", email)
	}
	if nick := col(t, doc, "public.users", "nickname"); !nick.Nullable || *nick.Constraints.MaxLength != 40 {
		t.Errorf("nickname = %+v", nick)
	}
	if country := col(t, doc, "public.users", "country"); country.Nullable || *country.Constraints.MaxLength != 2 {
		t.Errorf("country = %+v", country)
	}
	balance := col(t, doc, "public.users", "balance")
	if balance.Types[0] != contract.TypeNumber || *balance.Constraints.ExclusiveMaximum != 1e8 || *balance.Constraints.ExclusiveMinimum != -1e8 {
		t.Errorf("balance = %+v", balance)
	}
	if score := col(t, doc, "public.users", "score"); score.Types[0] != contract.TypeNumber || !score.Nullable {
		t.Errorf("score = %+v", score)
	}
	if active := col(t, doc, "public.users", "active"); active.Types[0] != contract.TypeBoolean || active.Nullable {
		t.Errorf("active = %+v", active)
	}
	if created := col(t, doc, "public.users", "created_at"); *created.Constraints.Format != "date-time" {
		t.Errorf("created_at = %+v", created)
	}
	tags := col(t, doc, "public.users", "tags")
	if tags.Types[0] != contract.TypeArray || tags.Items == nil || tags.Items.Types[0] != contract.TypeString || tags.Items.Path != "/public.users/tags[]" {
		t.Errorf("tags = %+v", tags)
	}
	if profile := col(t, doc, "public.users", "profile"); profile.Types[0] != contract.TypeAny {
		t.Errorf("profile = %+v", profile)
	}
	line := col(t, doc, "orders", "line")
	if line.Nullable || *line.Constraints.Minimum != 0 || *line.Constraints.Maximum != 65535 {
		t.Errorf("line = %+v", line)
	}
	if note := col(t, doc, "orders", "note"); !note.Nullable {
		t.Errorf("note = %+v", note)
	}
}

func TestParseColumnValuesWithoutInsertInput(t *testing.T) {
	doc := parse(t, "CREATE TABLE events (\n"+
		"  a int NOT NULL GENERATED ALWAYS AS IDENTITY,\n"+
		"  b int NOT NULL AUTO_INCREMENT,\n"+
		"  c int NOT NULL AS (a + b),\n"+
		"  d int NOT NULL,\n"+
		"  e int NOT NULL DEFAULT 0,\n"+
		"  f int CHECK (f IS NOT NULL),\n"+
		"  g serial\n"+
		");\n"+
		"ALTER TABLE ONLY events ALTER COLUMN d SET DEFAULT 7;\n"+
		"ALTER TABLE events ALTER COLUMN e DROP DEFAULT, ALTER f SET NOT NULL;\n"+
		"ALTER TABLE missing ALTER COLUMN x SET DEFAULT 1;\n")

	events := doc.Root.Properties["events"]
	if want := map[string]bool{"e": true, "f": true}; !reflect.DeepEqual(events.Required, want) {
		t.Errorf("required = %v, want %v", events.Required, want)
	}
	if g := col(t, doc, "events", "g"); g.Nullable {
		t.Errorf("serial column should not be nullable: %+v", g)
	}
}

func TestParseDialectSyntax(t *testing.T) {
	doc := parse(t, "CREATE TABLE `Shop`.`Item` (\n"+
		"  `Id` INT UNSIGNED NOT NULL AUTO_INCREMENT,\n"+
		"  `size` ENUM('s', 'm', 'l') NOT NULL DEFAULT 'm' COMMENT 'It\\'s; a size',\n"+
		"  [Label] NVARCHAR(MAX) NULL,\n"+
		"  grid integer[3][3],\n"+
		"  owner my_schema.owner_type,\n"+
		"  KEY idx_size (`size`),\n"+
		"  PRIMARY KEY (`Id`)\n"+
		") ENGINE=InnoDB;\n"+
		"CREATE FUNCTION f() RETURNS int AS $body$ BEGIN; RETURN 1; END; $body$ LANGUAGE plpgsql;\n"+
		"CREATE INDEX item_size ON `Shop`.`Item` (`size`);\n"+
		"CREATE TABLE copy AS SELECT * FROM `Shop`.`Item`;\n")

	if got := keys(doc.Root.Properties); !slices.Equal(got, []string{"Shop.Item"}) {
		t.Fatalf("tables = %v", got)
	}
	size := col(t, doc, "Shop.Item", "size")
	if !slices.Equal(size.Constraints.Enum, []string{"s", "m", "l"}) || size.Nullable {
		t.Errorf("size = %+v", size)
	}
	if id := col(t, doc, "Shop.Item", "Id"); *id.Constraints.Maximum != 4294967295 || id.Nullable {
		t.Errorf("Id = %+v", id)
	}
	if label := col(t, doc, "Shop.Item", "Label"); label.Constraints.MaxLength != nil || !label.Nullable {
		t.Errorf("Label = %+v", label)
	}
	grid := col(t, doc, "Shop.Item", "grid")
	if grid.Types[0] != contract.TypeArray || grid.Items.Types[0] != contract.TypeArray || grid.Items.Items.Types[0] != contract.TypeInteger {
		t.Errorf("grid = %+v", grid)
	}
	owner := col(t, doc, "Shop.Item", "owner")
	if owner.Types[0] != contract.TypeAny || *owner.Constraints.Format != "my_schema.owner_type" {
		t.Errorf("owner = %+v", owner)
	}
	if want := map[string]bool{"size": false}; doc.Root.Properties["Shop.Item"].Required["size"] != want["size"] {
		t.Errorf("size has a default and should not be required")
	}
}

func TestParseRejectsInvalidSQL(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"no tables", "CREATE INDEX i ON t (a);", "no CREATE TABLE"},
		{"empty", "", "no CREATE TABLE"},
		{"invalid encoding", "CREATE TABLE t (a \xff int);", "valid UTF-8"},
		{"unclosed comment", "CREATE TABLE t (a int); /* note", "unterminated block comment"},
		{"unclosed string", "CREATE TABLE t (a int DEFAULT 'x);", "unterminated string"},
		{"unclosed identifier", "CREATE TABLE \"t (a int);", "unterminated quoted identifier"},
		{"unclosed column list", "CREATE TABLE t (a int", "unclosed column list"},
		{"missing name", "CREATE TABLE (a int);", "missing a table name"},
		{"duplicate table", "CREATE TABLE t (a int); CREATE TABLE T (b int);", "defined more than once"},
		{"duplicate column", "CREATE TABLE t (a int, A text);", "column \"a\" more than once"},
		{"missing type", "CREATE TABLE t (a);", "missing data type"},
		{"empty definition", "CREATE TABLE t (a int,);", "empty column definition"},
		{"unbalanced parentheses", "CREATE TABLE t (a varchar(10 , b int);", "unclosed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := New().Parse(strings.NewReader(tt.input), contract.DefaultLimits())
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("got %v, want error containing %q", err, tt.want)
			}
		})
	}
}

func TestParseLimits(t *testing.T) {
	const input = "CREATE TABLE t (a int, b text[]);"
	tests := []struct {
		name   string
		limits contract.ParseLimits
		want   string
	}{
		{"byte limit", contract.ParseLimits{MaxBytes: int64(len(input)) - 1}, "maximum allowed size"},
		{"node limit", contract.ParseLimits{MaxNodes: 4}, "node count exceeds limit of 4"},
		{"table depth", contract.ParseLimits{MaxDepth: 2}, "depth exceeds limit of 2"},
		{"array depth", contract.ParseLimits{MaxDepth: 3}, "depth exceeds limit of 3"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := New().Parse(strings.NewReader(input), tt.limits)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("got %v, want error containing %q", err, tt.want)
			}
		})
	}
	if _, err := New().Parse(strings.NewReader(input), contract.ParseLimits{MaxNodes: 5, MaxDepth: 4}); err != nil {
		t.Fatalf("input within limits failed: %v", err)
	}
}

func TestAdapterMetadata(t *testing.T) {
	a := New()
	if a.Name() != "sql" || a.Kind() != contract.KindSchema || !slices.Equal(a.Extensions(), []string{".sql"}) {
		t.Fatalf("unexpected adapter metadata: %s %s %v", a.Name(), a.Kind(), a.Extensions())
	}
}

func FuzzSQLAdapter(f *testing.F) {
	f.Add("CREATE TABLE t (id int PRIMARY KEY, name varchar(20) NOT NULL);")
	f.Add("create table \"a\".\"b\" (x numeric(5,2) default 0, y text[]);")
	f.Add("CREATE TABLE t (a enum('x','y'), PRIMARY KEY (a)); ALTER TABLE t ALTER a SET DEFAULT 'x';")
	f.Add("CREATE TABLE t (a int /* c */ -- d\n);")
	f.Add("CREATE TABLE t (a int DEFAULT $$;$$);")
	f.Fuzz(func(t *testing.T, input string) {
		limits := contract.ParseLimits{MaxBytes: 4096, MaxDepth: 6, MaxNodes: 256}
		doc, err := New().Parse(strings.NewReader(input), limits)
		if err != nil {
			return
		}
		if len(doc.Root.Properties) == 0 {
			t.Fatal("parsed document has no tables")
		}
		for name, tbl := range doc.Root.Properties {
			if tbl == nil || tbl.Name != name || tbl.Required == nil {
				t.Fatalf("invalid table %q: %+v", name, tbl)
			}
			for col := range tbl.Required {
				if tbl.Properties[col] == nil || tbl.Properties[col].Nullable {
					t.Fatalf("required column %q of %q is missing or nullable", col, name)
				}
			}
		}
		again, err := New().Parse(strings.NewReader(input), limits)
		if err != nil || !reflect.DeepEqual(doc, again) {
			t.Fatal("parsing the same input twice yielded different contracts")
		}
	})
}
