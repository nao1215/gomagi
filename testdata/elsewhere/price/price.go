// Package price is a gomagi fixture: its tests reach the package it
// imports.
package price

import "example.com/elsewhere/limit"

// Discount returns the price after taking off off, never below zero.
func Discount(price, off int) int {
	return limit.Floor(limit.Sum(price, -off), 0)
}
