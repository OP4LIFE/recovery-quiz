// Package readmecheck checks that the top-level README stays true as the code
// changes (US-16): the commands, addresses, versions, variables and template
// parameters it documents exist, the architecture diagram draws every
// resource in template.yaml, the API table matches the router, its links
// resolve, and its list of unfinished parts names every open story. It holds
// only tests and needs nothing but the files in the repository.
package readmecheck
