package rrtree

import (
	"github.com/miekg/dns"
	"testing"
)

func TestTreeLookup(t *testing.T) {
	tree := NewRRTree()
	for _, text := range []string{"www.example. 60 IN A 192.0.2.1", "www.example. 60 IN A 192.0.2.2", "www.example. 60 IN AAAA 2001:db8::1"} {
		rr, err := dns.NewRR(text)
		if err != nil {
			t.Fatal(err)
		}
		tree.AddRecord(rr)
	}
	node, partial := tree.GetNode("www.example.")
	if partial || node.Name != "www" || len(node.Resources[dns.TypeA]) != 2 || len(node.Resources[dns.TypeAAAA]) != 1 {
		t.Fatalf("lookup: %+v partial=%v", node, partial)
	}
	if node.Resources[dns.TypeA][0].RR.(*dns.A).A.String() != "192.0.2.1" {
		t.Fatal("record lost")
	}
	node, partial = tree.GetNode("missing.example.")
	if !partial || node.Name != "example" {
		t.Fatal("closest ancestor not returned")
	}
	node, partial = tree.GetNode(".")
	if partial || node != tree.Node {
		t.Fatal("root lookup failed")
	}
	for _, text := range ROOTDNS {
		rr, err := dns.NewRR(text)
		if err != nil {
			t.Fatal(err)
		}
		node, partial = DefaultTree.GetNode(rr.Header().Name)
		if partial || len(node.Resources[dns.TypeA]) != 1 {
			t.Fatal("root server missing")
		}
	}
}
