package views

import (
	"errors"
	"math"
	"net/http"
	"strconv"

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
