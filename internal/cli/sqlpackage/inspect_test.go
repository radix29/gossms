package sqlpackage

import (
	"bytes"
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/radix29/gosmo/dac/dacpac"
	"github.com/radix29/gossms/internal/cli/output"
)

const testModel = `<?xml version="1.0" encoding="utf-8"?>
<DataSchemaModel FileFormatVersion="1.2" SchemaVersion="2.9" DspName="Microsoft.Data.Tools.Schema.Sql.Sql130DatabaseSchemaProvider" CollationLcid="1033" CollationCaseSensitive="False" xmlns="http://schemas.microsoft.com/sqlserver/dac/Serialization/2012/02">
	<Model>
		<Element Type="SqlTable" Name="[dbo].[T]">
			<Relationship Name="Columns">
				<Entry>
					<Element Type="SqlSimpleColumn" Name="[dbo].[T].[id]">
						<Property Name="IsNullable" Value="False" />
						<Relationship Name="TypeSpecifier">
							<Entry>
								<Element Type="SqlTypeSpecifier">
									<Relationship Name="Type">
										<Entry>
											<References ExternalSource="BuiltIns" Name="[int]" />
										</Entry>
									</Relationship>
								</Element>
							</Entry>
						</Relationship>
					</Element>
				</Entry>
			</Relationship>
			<Relationship Name="Schema">
				<Entry>
					<References ExternalSource="BuiltIns" Name="[dbo]" />
				</Entry>
			</Relationship>
		</Element>EXTRA
	</Model>
</DataSchemaModel>`

// testPackage writes a package with a table of three rows, and gives its path.
func testPackage(t *testing.T, extra string, rows []byte, counted int64) string {
	t.Helper()
	var b bytes.Buffer
	w := dacpac.NewWriter(&b)
	w.Metadata = dacpac.Metadata{Name: "app", Version: "1.0.0.0"}
	w.Origin.ProductName = "Tool, Version=1"
	w.Origin.ProductVersion = "9"
	w.Origin.Statistics = &dacpac.ExportStatistics{TableRowCount: counted}
	m, err := w.CreateModel()
	if err == nil {
		_, err = m.Write([]byte(strings.Replace(testModel, "EXTRA", extra, 1)))
	}
	var z *dacpac.CompressedPart
	if err == nil {
		z, err = dacpac.Compress(rows, 1)
	}
	if err == nil {
		err = w.AddRows("dbo", "T", z)
	}
	if err == nil {
		err = w.Close()
	}
	name := filepath.Join(t.TempDir(), "app.bacpac")
	if err == nil {
		err = os.WriteFile(name, b.Bytes(), 0o600)
	}
	if err != nil {
		t.Fatal(err)
	}
	return name
}

func ints(n ...int32) []byte {
	var b []byte
	for _, x := range n {
		b = binary.LittleEndian.AppendUint32(b, uint32(x))
	}
	return b
}

func runInspect(t *testing.T, file string) (*output.Result, error) {
	t.Helper()
	r, err := Read([]string{"/a:Inspect", "/sf:" + file}, Env{})
	if err != nil {
		t.Fatal(err)
	}
	return Run(context.Background(), r)
}

func field(res *output.Result, key string) string {
	for _, f := range res.Fields {
		if f.Key == key {
			return f.Value
		}
	}
	return "(none)"
}

func rowsOf(res *output.Result, set string) string {
	var out []string
	for _, s := range res.Sets {
		if s.Name == set {
			for _, row := range s.Rows {
				var cells []string
				for _, c := range row {
					cells = append(cells, *c)
				}
				out = append(out, strings.Join(cells, " "))
			}
		}
	}
	return strings.Join(out, "|")
}

func TestInspect(t *testing.T) {
	res, err := runInspect(t, testPackage(t, "", ints(1, 2, 3), 3))
	if err != nil || len(res.Errors) > 0 || len(res.Warnings) > 0 {
		t.Fatalf("%v, %v, %v", err, res.Errors, res.Warnings)
	}
	for key, want := range map[string]string{"name": "app", "platform": "SQL Server 2016", "containsData": "true",
		"createdBy": "Tool 9", "modelChecksum": "ok", "rows": "3", "dataBytes": "12", "sound": "true"} {
		if got := field(res, key); got != want {
			t.Errorf("%s: %q, want %q", key, got, want)
		}
	}
	if got := rowsOf(res, "objects"); got != "Table 1" {
		t.Errorf("objects: %s", got)
	}
	if got := rowsOf(res, "tables"); got != "dbo T 3 1 0 12" {
		t.Errorf("tables: %s", got)
	}
	if got := rowsOf(res, "parts"); !strings.HasPrefix(got, "model.xml ") || strings.Contains(got, "Data/") {
		t.Errorf("parts: %s", got)
	}
}

func TestInspectFindings(t *testing.T) {
	// Unknown contents and another count are warnings.
	res, err := runInspect(t, testPackage(t, `<Element Type="SqlNovelty" Name="[n]" />`, ints(1), 7))
	if err != nil || len(res.Errors) > 0 || len(res.Warnings) != 2 || field(res, "sound") != "true" {
		t.Errorf("%v, %v, %v", err, res.Errors, res.Warnings)
	}
	if got := rowsOf(res, "unknown"); got != "Novelty [n] unknown type" {
		t.Errorf("unknown: %s", got)
	}
	// Damage is an error, and the rest is shown.
	res, err = runInspect(t, testPackage(t, "", append(ints(1, 2), 0), 2))
	if err != nil || len(res.Errors) != 1 || res.Errors[0].Code != output.CodeGeneralError || field(res, "sound") != "false" ||
		field(res, "rows") != "2" || !strings.Contains(rowsOf(res, "damage"), "row 3") {
		t.Errorf("%v, %+v", err, res)
	}

	dir := t.TempDir()
	junk := filepath.Join(dir, "junk.dacpac")
	if err := os.WriteFile(junk, []byte("not a zip"), 0o600); err != nil {
		t.Fatal(err)
	}
	for file, code := range map[string]output.Code{junk: output.CodeGeneralError, filepath.Join(dir, "none"): output.CodeUsageError} {
		_, err := runInspect(t, file)
		if e, ok := err.(*output.Error); !ok || e.Code != code {
			t.Errorf("%s: %v", file, err)
		}
	}
}

func TestRunNotAvailable(t *testing.T) {
	r, err := Read([]string{"/a:Export", "/ssn:s"}, Env{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = Run(context.Background(), r)
	if e, ok := err.(*output.Error); !ok || e.Code != output.CodeUsageError || !strings.Contains(e.Hint, "Inspect") {
		t.Errorf("%v", err)
	}
}
