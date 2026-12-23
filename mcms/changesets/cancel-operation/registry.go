package canceloperation

import (
	"github.com/smartcontractkit/cld-changesets/internal/familyregistry"
)

// Registration describes one chain family's cancel-operation implementation.
type Registration = familyregistry.Registration[Sequence, SeqInput]

// Registry holds per-family cancel-operation sequences.
var Registry = familyregistry.New[Sequence, SeqInput]("mcms cancel-operation")
