package access

import (
	"context"
	"crypto/rand"
	"errors"
	"slices"

	"scion"
	"scion/opgrant"

	"jst_dev/server/access/api"
)

// Scion's engine fences a check with two current reads. Each read goes to
// JetStream. Only validation of the immutable snapshot is cached.
type operationReader struct{ s *Store }

func (r operationReader) ReadSnapshot(ctx context.Context, id string) (*scion.Snapshot, error) {
	if id != realm {
		return nil, scion.ErrInvalidInput
	}
	t, err := r.s.read(ctx)
	if err != nil {
		return nil, err
	}
	return t.snap, nil
}

func (r operationReader) Read(ctx context.Context, id string) (scion.StateData, error) {
	if id != realm {
		return scion.StateData{}, scion.ErrInvalidInput
	}
	t, err := r.s.read(ctx)
	if err != nil {
		return scion.StateData{}, err
	}
	return t.Authority, nil
}

func (operationReader) Update(context.Context, string, func(*scion.StateData) (*scion.Transition, error)) error {
	return api.ErrDenied
}

func (s *Store) configureOperations() error {
	// Proofs live only inside one boundary call. Each process can pin a new,
	// independent signer at startup without sharing secrets or persisting tokens.
	var secret opgrant.SigningSecret
	if _, err := rand.Read(secret[:]); err != nil {
		return err
	}
	engine := scion.Engine{Store: operationReader{s}, Clock: s.clock, Policy: scion.StandardPolicy()}
	issuer, err := opgrant.NewIssuer(engine, realm, "web", "local", secret)
	if err != nil {
		return err
	}
	s.issuer = issuer
	s.verifier, err = opgrant.NewVerifier(realm, "web", []opgrant.VerificationKey{issuer.VerificationKey()}, engine.Policy, s.clock)
	return err
}

func (t *transaction) watermark() opgrant.Watermark {
	return opgrant.Watermark{RootEpoch: t.Authority.Root.Epoch, Revision: t.Authority.Revision}
}

func (s *Store) verify(token string, caller opgrant.Principal, op opgrant.Operation) error {
	s.mu.Lock()
	floor := s.floor
	s.mu.Unlock()
	_, err := s.verifier.Verify(token, caller, op, floor)
	return err
}

// Authorize verifies every required acting grant against the authenticated
// caller and the actual command before dispatch. No proof crosses NATS.
func (s *Store) Authorize(ctx context.Context, caller opgrant.Principal, resource []string, command []byte, actions ...string) error {
	if s == nil || s.issuer == nil || s.verifier == nil || len(actions) == 0 || len(resource) == 0 || slices.Contains(resource, "*") || slices.Contains(resource, "{subject}") || scion.ValidateResource(resource) != nil {
		return api.ErrDenied
	}
	op := opgrant.Operation{Resource: resource, Command: command}
	tokens := make([]string, len(actions))
	for i, action := range actions {
		if _, known := choices[action]; !known || !guestActionAllowed(caller.SubjectID, action) {
			return api.ErrDenied
		}
		op.Permission = action
		token, err := s.issuer.Issue(ctx, caller, op)
		if err != nil {
			switch scion.Reason(err) {
			case "insufficient_acting", "unknown_subject", "subject_deleted", "invalid_input":
				return api.ErrDenied
			}
			if errors.Is(err, opgrant.ErrExpired) {
				return api.ErrDenied
			}
			return err
		}
		tokens[i] = token
	}
	// Verify after all checks so a new revision cannot combine rights from
	// separate roles across a concurrent reassignment.
	for i, token := range tokens {
		op.Permission = actions[i]
		if err := s.verify(token, caller, op); err != nil {
			return api.ErrDenied
		}
	}
	return ctx.Err()
}
