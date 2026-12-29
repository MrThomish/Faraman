// Package view helps modules to describe their tables.
package view

import (
	"slices"

	"github.com/MrThomish/faraman/internal/contract"
)

// State is a possible value of a column made with States.
func State(tone contract.Tone, en, fr string) contract.State {
	return contract.State{Tone: tone, Label: contract.Text{"en": en, "fr": fr}}
}

// Column describes a column.
func Column(id string, t contract.Type, en, fr string) contract.Column {
	return contract.Column{ID: id, Type: t, Title: contract.Text{"en": en, "fr": fr}}
}

// Searched makes a column part of the global search.
func Searched(c contract.Column) contract.Column {
	c.Search = true
	return c
}

// States describes a column whose values are known in advance.
func States(id, en, fr string, s map[string]contract.State) contract.Column {
	c := Column(id, contract.TypeState, en, fr)
	c.States = s
	return c
}

// Field is a column and how to fill it. Columns that would be empty or the
// same everywhere are left out with Hidden.
type Field[T any] struct {
	Column contract.Column
	Cell   func(T) string
	Hidden bool
}

// Fill makes the columns of a view, and one row for each item.
func Fill[T any](v *contract.View, items []T, fields []Field[T]) {
	if v.Kind == "" {
		v.Kind = contract.KindTable
	}
	v.Rows = [][]string{}
	fields = slices.DeleteFunc(fields, func(f Field[T]) bool { return f.Hidden })
	for _, f := range fields {
		v.Columns = append(v.Columns, f.Column)
	}
	for _, item := range items {
		row := make([]string, len(fields))
		for i, f := range fields {
			row[i] = f.Cell(item)
		}
		v.Rows = append(v.Rows, row)
	}
}
