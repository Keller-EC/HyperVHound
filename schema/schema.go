// Package schema contains the BloodHound extension: the definition of the
// node and relationship kinds, the Tier Zero rules and the saved queries.
package schema

import _ "embed"

// Definition is schema.json. Without it BloodHound shows the nodes but does
// not use the relationships in pathfinding.
//
//go:embed schema.json
var Definition []byte

// TierZeroRules is pz_rules.json. A host of a domain controller has to be
// protected like the domain controller itself.
//
//go:embed pz_rules.json
var TierZeroRules []byte

// SavedQueries is saved_queries.json.
//
//go:embed saved_queries.json
var SavedQueries []byte
