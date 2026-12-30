package views

import (
	"errors"
	"math"
	"net/http"
	"reflect"
	"strconv"
	"strings"

	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/templates"
	"github.com/rroblf01/foundry/v3/web"
)

// ErrPageOutOfRange reports a page number outside the paginator range.
var ErrPageOutOfRange = errors.New("views: page out of range")

// Paginator splits a result count into fixed-size pages.
type Paginator struct {
	Count    int
	PerPage  int
	NumPages int
}

// NewPaginator returns a paginator. PerPage defaults to 20 when it is not
// positive.
func NewPaginator(count, perPage int) *Paginator {
	if perPage <= 0 {
		perPage = 20
	}
	if count < 0 {
		count = 0
	}
	numPages := 0
	if count > 0 {
		numPages = int(math.Ceil(float64(count) / float64(perPage)))
	}
	return &Paginator{Count: count, PerPage: perPage, NumPages: numPages}
}

// Page returns the requested page. Page numbers start at 1. An empty result
// set still accepts page 1.
func (p *Paginator) Page(number int) (*Page, error) {
	if number < 1 {
		return nil, ErrPageOutOfRange
	}
	if p.NumPages == 0 {
		if number != 1 {
			return nil, ErrPageOutOfRange
		}
	} else if number > p.NumPages {
		return nil, ErrPageOutOfRange
	}
	page := &Page{Number: number, Paginator: p}
	if p.Count > 0 {
		page.StartIndex = (number-1)*p.PerPage + 1
		page.EndIndex = page.StartIndex + p.PerPage - 1
		if page.EndIndex > p.Count {
			page.EndIndex = p.Count
		}
	}
	page.HasPrev = number > 1
	page.HasNext = number < p.NumPages
	return page, nil
}

// GetPage is the forgiving form of Page, like Django's get_page: an invalid
// number gives the first page and one out of range the last.
func (p *Paginator) GetPage(raw string) *Page {
	number, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		number = 1
	}
	last := max(p.NumPages, 1)
	if number < 1 || number > last {
		number = last
	}
	page, _ := p.Page(number)
	return page
}

// ElidedPageRange returns the page numbers around number, onEachSide of it and
// onEnds at both ends, with 0 marking each omitted run.
func (p *Paginator) ElidedPageRange(number, onEachSide, onEnds int) []int {
	var pages []int
	previous := 0
	for page := 1; page <= p.NumPages; page++ {
		near := page >= number-onEachSide && page <= number+onEachSide
		if !near && page > onEnds && page <= p.NumPages-onEnds {
			continue
		}
		switch {
		case page == previous+2:
			pages = append(pages, page-1)
		case page > previous+2:
			pages = append(pages, 0)
		}
		pages = append(pages, page)
		previous = page
	}
	return pages
}

// PageRange returns the page numbers, useful for navigation templates.
func (p *Paginator) PageRange() []int {
	pages := make([]int, p.NumPages)
	for i := range pages {
		pages[i] = i + 1
	}
	return pages
}

// Page is one page of a paginated result.
type Page struct {
	Number     int
	Paginator  *Paginator
	Items      any
	HasNext    bool
	HasPrev    bool
	StartIndex int
	EndIndex   int
}

// HasPrevious reports whether there is a page before this one.
func (p *Page) HasPrevious() bool { return p.HasPrev }

// HasOtherPages reports whether there is more than one page.
func (p *Page) HasOtherPages() bool { return p.HasPrev || p.HasNext }

// ObjectList returns the items of the page.
func (p *Page) ObjectList() any { return p.Items }

// TemplateItems lets templates write {% for item in page_obj %}.
func (p *Page) TemplateItems() []any {
	value := reflect.ValueOf(p.Items)
	if value.Kind() != reflect.Slice && value.Kind() != reflect.Array {
		return nil
	}
	items := make([]any, value.Len())
	for i := range items {
		items[i] = value.Index(i).Interface()
	}
	return items
}

// NextPageNumber returns the next page, or the current one on the last page.
func (p *Page) NextPageNumber() int {
	if p.HasNext {
		return p.Number + 1
	}
	return p.Number
}

// PreviousPageNumber returns the previous page, or the current one on the
// first page.
func (p *Page) PreviousPageNumber() int {
	if p.HasPrev {
		return p.Number - 1
	}
	return p.Number
}

// PageFromRequest reads ?page= from the request and returns the matching page.
func PageFromRequest(r *web.Request, paginator *Paginator) (*Page, error) {
	number := 1
	if raw := r.URL.Query().Get("page"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			return nil, ErrPageOutOfRange
		}
		number = parsed
	}
	return paginator.Page(number)
}

// PaginateSlice paginates an in-memory slice.
func PaginateSlice[T any](items []T, number, perPage int) (*Page, error) {
	paginator := NewPaginator(len(items), perPage)
	page, err := paginator.Page(number)
	if err != nil {
		return nil, err
	}
	start := (page.Number - 1) * paginator.PerPage
	end := start + paginator.PerPage
	if start > len(items) {
		start = len(items)
	}
	if end > len(items) {
		end = len(items)
	}
	page.Items = items[start:end]
	return page, nil
}

// PaginatedListView renders a queryset page as object_list. It exposes
// page_obj, paginator and is_paginated alongside object_list.
func PaginatedListView[T any](name string, queryset func(*web.Request) *orm.QuerySet[T], perPage int) web.Handler {
	return func(w http.ResponseWriter, r *web.Request) {
		if queryset == nil {
			web.ServerError(w, r, errNoQueryset)
			return
		}
		ctx := r.Context()
		count, err := queryset(r).Count(ctx)
		if err != nil {
			web.ServerError(w, r, err)
			return
		}
		paginator := NewPaginator(int(count), perPage)
		page, err := PageFromRequest(r, paginator)
		if err != nil {
			web.NotFound(w, r)
			return
		}
		offset := int64((page.Number - 1) * paginator.PerPage)
		items, err := queryset(r).Limit(int64(paginator.PerPage)).Offset(offset).All(ctx)
		if err != nil {
			web.ServerError(w, r, err)
			return
		}
		page.Items = items
		Render(w, r, name, named[T](templates.D{
			"object_list":  items,
			"page_obj":     page,
			"paginator":    paginator,
			"is_paginated": paginator.NumPages > 1,
		}))
	}
}
