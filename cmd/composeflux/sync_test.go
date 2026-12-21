package main

import (
	"github.com/alecthomas/kong"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("sync command parsing", func() {
	parse := func(extra ...string) cliConfig {
		var parsed cliConfig
		parser, err := newParser(&parsed, kong.Exit(func(int) {}))
		Expect(err).NotTo(HaveOccurred())
		args := append([]string{"sync", "--repo-url", "git@example.com:repo.git", "--stack-path", "stacks"}, extra...)
		ctx, err := parser.Parse(args)
		Expect(err).NotTo(HaveOccurred())
		Expect(ctx.Command()).To(Equal("sync"))
		return parsed
	}

	It("defaults to drift-based sync", func() {
		Expect(parse().Sync.Force).To(BeFalse())
	})

	It("accepts --force", func() {
		Expect(parse("--force").Sync.Force).To(BeTrue())
	})
})
