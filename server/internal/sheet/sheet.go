// Package sheet reads records from uploaded Excel files and makes the templates
// for them. A file is written completely or not at all.
package sheet

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/xuri/excelize/v2"

	"aftersales/internal/core"
	"aftersales/internal/db"
)

const (
	maxBytes    = 10 << 20
	maxUnzipped = 200 << 20
	maxRows     = 20_000
	maxProblems = 200
)

type Column struct {
	Field    string // the name errors use, and the key in Row
	Zh, En   string
	Required bool
	Example  string
	Hint     string
}

func (c Column) title() string { return c.Zh + " / " + c.En }

type Row struct {
	Line   int
	values map[string]string
}

func (r Row) Get(field string) string { return r.values[field] }

// Int reads a whole number; an empty cell gives nil.
func (r Row) Int(field string) (*int, error) {
	v := r.values[field]
	if v == "" {
		return nil, nil
	}
	f, err := strconv.ParseFloat(strings.ReplaceAll(v, ",", ""), 64)
	if err != nil || f < 0 || f > 1_000_000 || f != float64(int(f)) {
		return nil, core.Invalid("invalid", field)
	}
	n := int(f)
	return &n, nil
}

// Date reads a date cell, or text written year first. Day-first and month-first
// text cannot be told apart, so it is refused.
func (r Row) Date(field string) (time.Time, error) {
	v := r.values[field]
	if n, err := strconv.ParseFloat(v, 64); err == nil && n > 20_000 && n < 80_000 {
		t, err := excelize.ExcelDateToTime(n, false)
		return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC), err
	}
	for _, layout := range []string{"2006-1-2", "2006/1/2", "2006.1.2", "2006年1月2日"} {
		if t, err := time.Parse(layout, v); err == nil {
			return t, nil
		}
	}
	return time.Time{}, core.Invalid("bad_date", field)
}

type Problem struct {
	Line  int    `json:"line"`
	Field string `json:"field"`
	Code  string `json:"code"`
}

type Result struct {
	Rows     int       `json:"rows"`
	Saved    bool      `json:"saved"`
	Problems []Problem `json:"problems"`
	More     bool      `json:"more"` // there are further problems beyond those listed
}

var scientific = regexp.MustCompile(`^\d(\.\d+)?E\+\d+$`)

// read returns the filled rows of the first worksheet. Columns are found by
// their title, in either language, so their order does not matter.
func read(data []byte, columns []Column) (rows []Row, problems []Problem, err error) {
	f, err := excelize.OpenReader(bytes.NewReader(data), excelize.Options{RawCellValue: true, UnzipSizeLimit: maxUnzipped, UnzipXMLSizeLimit: 32 << 20})
	if err != nil {
		return nil, nil, core.Invalid("not_excel", "sheet")
	}
	defer f.Close()
	it, err := f.Rows(f.GetSheetName(0))
	if err != nil {
		return nil, nil, core.Invalid("not_excel", "sheet")
	}
	defer it.Close()
	at := map[int]Column{}
	for line := 1; it.Next(); line++ {
		cells, err := it.Columns(excelize.Options{RawCellValue: true})
		if err != nil {
			return nil, nil, core.Invalid("not_excel", "sheet")
		}
		if line == 1 {
			for i, cell := range cells {
				for _, part := range strings.Split(strings.TrimRight(strings.TrimSpace(cell), "*"), "/") {
					for _, c := range columns {
						if p := strings.TrimSpace(part); strings.EqualFold(p, c.Zh) || strings.EqualFold(p, c.En) {
							at[i] = c
						}
					}
				}
			}
			for _, c := range columns {
				found := false
				for _, x := range at {
					found = found || x.Field == c.Field
				}
				if c.Required && !found {
					problems = append(problems, Problem{1, c.Field, "column_missing"})
				}
			}
			if problems != nil {
				return nil, problems, nil
			}
			continue
		}
		row, filled := Row{line, map[string]string{}}, false
		for i, cell := range cells {
			if c, ok := at[i]; ok {
				row.values[c.Field] = strings.TrimSpace(cell)
				filled = filled || row.values[c.Field] != ""
			}
		}
		if !filled {
			continue
		}
		if len(rows) == maxRows {
			return nil, nil, core.Invalid("too_many_rows", "sheet")
		}
		for _, c := range columns {
			if v := row.values[c.Field]; c.Required && v == "" {
				problems = append(problems, Problem{line, c.Field, "required"})
			} else if scientific.MatchString(v) {
				problems = append(problems, Problem{line, c.Field, "number_rounded"}) // Excel already lost digits
			}
		}
		rows = append(rows, row)
	}
	return rows, problems, it.Error()
}

var errDryRun = errors.New("dry run")

// Import checks an uploaded file, and writes it when the form says save=1 and
// nothing is wrong. Checking runs the same code and then rolls back.
func Import(d *db.DB, permission string, columns []Column, prepare func(context.Context, pgx.Tx, *http.Request) (func(Row) error, error)) func(*http.Request) (any, error) {
	return func(r *http.Request) (any, error) {
		ctx, a := r.Context(), core.ActorFrom(r.Context())
		if !a.Can(permission) {
			return nil, core.Forbidden
		}
		r.Body = http.MaxBytesReader(nil, r.Body, maxBytes+1<<20)
		if err := r.ParseMultipartForm(4 << 20); err != nil {
			return nil, core.Invalid("sheet_too_large", "sheet")
		}
		defer r.MultipartForm.RemoveAll()
		f, _, err := r.FormFile("file")
		if err != nil {
			return nil, core.Invalid("required", "sheet")
		}
		defer f.Close()
		data, err := io.ReadAll(f)
		if err != nil {
			return nil, err
		}
		rows, problems, err := read(data, columns)
		if err != nil {
			return nil, err
		}
		if len(rows) == 0 && problems == nil {
			return nil, core.Invalid("no_rows", "sheet")
		}
		out := Result{Rows: len(rows), Problems: problems}
		bad := map[int]bool{}
		for _, p := range problems {
			bad[p.Line] = true
		}
		err = d.As(ctx, a, permission, func(tx pgx.Tx) error {
			save, err := prepare(ctx, tx, r)
			if err != nil {
				return err
			}
			for _, row := range rows {
				if bad[row.Line] {
					continue
				}
				if _, err := tx.Exec(ctx, "savepoint line"); err != nil {
					return err
				}
				err := save(row)
				var e *core.Error
				if errors.As(err, &e) {
					out.Problems = append(out.Problems, Problem{row.Line, e.Field, e.Code})
					_, err = tx.Exec(ctx, "rollback to savepoint line")
				}
				if err != nil {
					return fmt.Errorf("line %d: %w", row.Line, err)
				}
				if _, err := tx.Exec(ctx, "release savepoint line"); err != nil {
					return err
				}
				if len(out.Problems) > maxProblems {
					break
				}
			}
			if len(out.Problems) > 0 || r.FormValue("save") != "1" {
				return errDryRun
			}
			return nil
		})
		if err != nil && !errors.Is(err, errDryRun) {
			return nil, err
		}
		out.Saved = err == nil
		if len(out.Problems) > maxProblems {
			out.Problems, out.More = out.Problems[:maxProblems], true
		}
		if out.Problems == nil {
			out.Problems = []Problem{}
		}
		return out, nil
	}
}

// Template makes an empty file with the columns, and an example on a second sheet.
func Template(name string, columns []Column) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		data, err := template(columns)
		if err != nil {
			core.WriteError(w, r, err)
			return
		}
		w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
		w.Header().Set("Content-Disposition", `attachment; filename="`+name+`.xlsx"`)
		w.Write(data)
	}
}

func template(columns []Column) ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()
	const main, help = "数据 Data", "说明 Help"
	bold, err := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}})
	if err != nil {
		return nil, err
	}
	text, err := f.NewStyle(&excelize.Style{NumFmt: 49}) // text, so Excel keeps leading zeros
	if err != nil {
		return nil, err
	}
	_, newErr := f.NewSheet(help)
	errs := []error{f.SetSheetName("Sheet1", main), newErr, f.SetSheetRow(help, "A1", &[]string{"列 / Column", "必填 / Required", "示例 / Example", "说明 / Notes"})}
	for i, c := range columns {
		title, required := c.title(), ""
		if c.Required {
			title, required = title+" *", "是 / Yes"
		}
		col, _ := excelize.ColumnNumberToName(i + 1)
		errs = append(errs, f.SetColStyle(main, col, text), f.SetCellStr(main, col+"1", title), f.SetColWidth(main, col, col, 26),
			f.SetSheetRow(help, fmt.Sprintf("A%d", i+2), &[]string{c.title(), required, c.Example, c.Hint}))
	}
	errs = append(errs, f.SetRowStyle(main, 1, 1, bold), f.SetRowStyle(help, 1, 1, bold), f.SetColWidth(help, "A", "C", 28), f.SetColWidth(help, "D", "D", 70))
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	b, err := f.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}
