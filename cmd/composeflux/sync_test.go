package main

import (
	"github.com/alecthomas/kong"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("SyncCmd flags", func() {
	parse := func(args ...string) SyncCmd {
		var root struct {
			Sync SyncCmd `cmd:""`
		}
		parser, err := kong.New(&root)
		Expect(err).NotTo(HaveOccurred())
		_, err = parser.Parse(append([]string{"sync", "--stack-path", "stacks", "--repo-url", "git@example.com"}, args...))
		Expect(err).NotTo(HaveOccurred())
		return root.Sync
	}

	It("defaults to drift-based sync", func() {
		Expect(parse().Force).To(BeFalse())
	})

	It("enables forced sync with --force", func() {
		Expect(parse("--force").Force).To(BeTrue())
	})
})
