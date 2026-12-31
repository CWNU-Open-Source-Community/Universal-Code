package waitgraph

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"strconv"
	"sync"
	"testing"
)

// These cases exercise the public acquire/release pair, not the DFS in isolation.
// Each subbenchmark starts with root -> branch -> n leaves and one unrelated edge.
// Controls must still traverse the branch and reject real cycles.
func BenchmarkWaitGraphAcquireShapes(b *testing.B) {
	for _, n := range []int{8, 128, 1024} {
		for _, shape := range []string{"new-leaf", "new-source", "repeat-branch", "traverse-unrelated", "reject-cycle"} {
			b.Run(fmt.Sprintf("%s/%d", shape, n), func(b *testing.B) {
				g := New()
				put := func(f, t Node) {
					if _, err := g.Acquire(f, t); err != nil {
						b.Fatal(err)
					}
				}
				root, branch := Agent("root"), Agent("branch")
				put(root, branch)
				for i := 0; i < n; i++ {
					put(branch, Agent("leaf-"+strconv.Itoa(i)))
				}
				outside, end := Agent("outside"), Agent("outside-end")
				put(outside, end)
				var from, to Node
				switch shape {
				case "new-leaf":
					from, to = branch, Agent("temporary-leaf")
				case "new-source":
					from, to = Agent("temporary-source"), branch
				case "repeat-branch":
					from, to = root, branch
				case "traverse-unrelated":
					from, to = outside, branch
				case "reject-cycle":
					from, to = branch, root
				}
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					release, err := g.Acquire(from, to)
					if shape == "reject-cycle" {
						if !errors.Is(err, ErrCycle) {
							b.Fatalf("missing cycle: %v", err)
						}
					} else {
						if err != nil {
							b.Fatal(err)
						}
						release()
					}
				}
			})
		}
	}
}

func TestWaitGraphDuplicateUntilLastReleaseAndCancel(t *testing.T) {
	g := New()
	a, b, c := Agent("a"), Agent("b"), Agent("c")
	keep, err := g.Acquire(a, b)
	if err != nil {
		t.Fatal(err)
	}
	chain, err := g.Acquire(b, c)
	if err != nil {
		t.Fatal(err)
	}
	const n = 16
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var ready, done sync.WaitGroup
	ready.Add(n)
	done.Add(n)
	for i := 0; i < n; i++ {
		go func() {
			defer done.Done()
			// Same caller-owned lifetime as a blocked worker; Enter itself does
			// not promise that cancelling a context releases an edge.
			_, release, err := Enter(ctx, g, a, b)
			if err != nil {
				t.Error(err)
				ready.Done()
				return
			}
			defer release()
			ready.Done()
			<-ctx.Done()
		}()
	}
	ready.Wait()
	reverse := func() {
		t.Helper()
		if _, err := g.Acquire(c, a); !errors.Is(err, ErrCycle) {
			t.Fatalf("accepted cycle: %v", err)
		}
	}
	reverse()
	cancel()
	done.Wait()
	reverse()
	keep()
	keep()
	back, err := g.Acquire(c, a)
	if err != nil {
		t.Fatalf("stale path after last release: %v", err)
	}
	back()
	chain()
	if len(g.nodes) != 0 || len(g.edges) != 0 || g.edgeCount != 0 {
		t.Fatal("orphaned edges or nodes")
	}
}

func TestWaitGraphSparseAdmissionMatchesReference(t *testing.T) {
	g := New()
	const size = 24
	type lease struct {
		from, to int
		release  func()
	}
	var counts [size][size]int
	var live []lease
	rng := rand.New(rand.NewSource(20261230))
	reachable := func(start, end int) bool {
		seen := [size]bool{}
		queue := []int{start}
		for len(queue) > 0 {
			v := queue[0]
			queue = queue[1:]
			if v == end {
				return true
			}
			if seen[v] {
				continue
			}
			seen[v] = true
			for w, c := range counts[v] {
				if c > 0 && !seen[w] {
					queue = append(queue, w)
				}
			}
		}
		return false
	}
	for step := 0; step < 5000; step++ {
		if len(live) > 0 && rng.Intn(4) == 0 {
			k := rng.Intn(len(live))
			l := live[k]
			l.release()
			l.release()
			counts[l.from][l.to]--
			live[k] = live[len(live)-1]
			live = live[:len(live)-1]
			continue
		}
		f, y := rng.Intn(size), rng.Intn(size)
		wantCycle := reachable(y, f)
		release, err := g.Acquire(Agent(strconv.Itoa(f)), Agent(strconv.Itoa(y)))
		if wantCycle {
			if !errors.Is(err, ErrCycle) {
				t.Fatalf("step %d edge %d→%d: want cycle, got %v", step, f, y, err)
			}
		} else {
			if err != nil {
				t.Fatalf("step %d edge %d→%d: %v", step, f, y, err)
			}
			counts[f][y]++
			live = append(live, lease{f, y, release})
		}
	}
	for _, l := range live {
		l.release()
	}
	if len(g.nodes) != 0 || len(g.edges) != 0 || g.edgeCount != 0 {
		t.Fatal("reference sequence leaked state")
	}
}

func TestWaitGraphSparseAdmissionAtCapacity(t *testing.T) {
	g := New()
	root := Agent("root")
	for i := 1; i < MaxActiveNodes; i++ {
		if _, err := g.Acquire(root, Agent(strconv.Itoa(i))); err != nil {
			t.Fatal(err)
		}
	}
	hold, err := g.Acquire(root, Agent("1"))
	if err != nil {
		t.Fatalf("existing edge at capacity: %v", err)
	}
	hold()
	if _, err := g.Acquire(Agent("1"), root); !errors.Is(err, ErrCycle) {
		t.Fatalf("cycle must retain precedence at capacity: %v", err)
	}
	for _, edge := range [][2]Node{{Agent("fresh"), Agent("1")}, {root, Agent("fresh")}} {
		if _, err := g.Acquire(edge[0], edge[1]); !errors.Is(err, ErrGraphCapacity) {
			t.Fatalf("new endpoint: %v", err)
		}
	}
	if len(g.nodes) != MaxActiveNodes || len(g.edges) != 1 || g.edgeCount != MaxActiveNodes-1 {
		t.Fatalf("capacity rejection mutated graph: nodes=%d rows=%d edges=%d", len(g.nodes), len(g.edges), g.edgeCount)
	}
}

// Enter is the context-carrying call used by workers. These two controls
// cover a quiet process and a parent already holding one wait respectively.
func BenchmarkWaitGraphEnterQuiet(b *testing.B) {
	for _, active := range []bool{false, true} {
		b.Run(fmt.Sprintf("one-parent-%t", active), func(b *testing.B) {
			ctx := context.Background()
			g := New()
			if active {
				p, free, err := Enter(ctx, g, Agent("parent"), Agent("worker"))
				if err != nil {
					b.Fatal(err)
				}
				defer free()
				ctx = p
			}
			root, leaf := Agent("root"), Agent("leaf")
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_, release, err := Enter(ctx, g, root, leaf)
				if err != nil {
					b.Fatal(err)
				}
				release()
			}
		})
	}
}

func TestWaitGraphSparseAdmissionAtEdgeCapacity(t *testing.T) {
	g := New()
	// All sources wait only on distinct terminal nodes. This reaches the
	// edge limit while remaining well below the node limit.
	const targets = 64
	var firstRelease func()
	for i := 0; i < MaxActiveEdges; i++ {
		release, err := g.Acquire(Agent("s"+strconv.Itoa(i/targets)), Agent("t"+strconv.Itoa(i%targets)))
		if err != nil {
			t.Fatalf("fill edge %d: %v", i, err)
		}
		if i == MaxActiveEdges-1 {
			firstRelease = release
		}
	}
	a, b, leaf := Agent("s0"), Agent("s1"), Agent("t0")
	duplicate, err := g.Acquire(a, leaf)
	if err != nil {
		t.Fatalf("duplicate while full: %v", err)
	}
	duplicate()
	duplicate()
	if _, err := g.Acquire(leaf, a); !errors.Is(err, ErrCycle) {
		t.Fatalf("cycle must precede edge budget: %v", err)
	}
	if _, err := g.Acquire(a, b); !errors.Is(err, ErrGraphCapacity) {
		t.Fatalf("new edge among active nodes: %v", err)
	}
	firstRelease()
	replacement, err := g.Acquire(a, b)
	if err != nil {
		t.Fatalf("failed after freeing one slot: %v", err)
	}
	if g.edgeCount != MaxActiveEdges {
		t.Fatalf("edge count changed: %d", g.edgeCount)
	}
	replacement()
}
