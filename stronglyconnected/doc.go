// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package stronglyconnected finds the strongly connected components of a
// directed graph by Tarjan's algorithm, on stacks of its own rather than by
// recursion, so a graph as deep as it is large exhausts no goroutine stack.
// Components condenses a graph given whole as adjacency lists; a Search reads
// one edge at a time, as it reaches each, and tells its Visitor of each vertex
// it leaves and each component it closes. It knows no morphic concept and
// imports only the standard library, so every package that condenses a graph
// shares one copy of the algorithm.
package stronglyconnected
