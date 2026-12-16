package sessionizer

import (
	"slices"
	"time"

	"github.com/JtheGunner/ticktack/internal/config"
	"github.com/JtheGunner/ticktack/internal/resolver"
)

// referenceContextMaxAge is the age limit under which tickets are decided,
// whatever limit is configured. Short blocks are only folded when they are
// confirmed time, so the limit would otherwise change which of two alternating
// tickets wins.
const referenceContextMaxAge = config.DefaultContextMaxAge

// part is a stretch of a block with its attribution under the configured age
// limit. confirmed is set when the context was confirmed under
// referenceContextMaxAge and the configured limit does not lower it.
type part struct {
	Block
	confirmed bool
}

// withParts gives every reference block the pieces of the actual blocks that
// cover it. Both lists cover the same presence time with the same tickets;
// they differ only in tiers, reasons and where stale time starts.
func withParts(reference, actual []Block) []Block {
	for i, r := range reference {
		for _, a := range actual {
			start, end := maxTime(r.Start, a.Start), minTime(r.End, a.End)
			if !end.After(start) {
				continue
			}
			a.Start, a.End = start, end
			reference[i].parts = append(reference[i].parts, part{Block: a, confirmed: a.Tier == r.Tier && tierRank[r.Tier] >= tierRank[resolver.TierLearned]})
		}
	}
	return reference
}

func concatParts(a, b []part) []part {
	return append(slices.Clip(a), b...)
}

// joinParts returns the parts of the block that results from merging or
// folding blocks[i] into blocks[target].
//
// A part of the short block takes the attribution of the part of the target it
// touches, as the whole block does under the reference limit. It keeps its own
// when that would confirm time the configured limit, or a neutral app, leaves
// unconfirmed. Folded time never gets a tier above either enclosing side, and
// lowers the target to its own tier.
func joinParts(blocks []Block, i, target int, folded bool) []part {
	short, into := blocks[i].parts, slices.Clone(blocks[target].parts)
	if len(short) == 0 || len(into) == 0 {
		return nil
	}
	anchor := into[0]
	if target < i {
		anchor = into[len(into)-1]
	}
	ceiling := anchor
	if folded {
		if other := adjacentPart(blocks, i, 2*i-target); tierRank[other.Tier] < tierRank[ceiling.Tier] {
			ceiling.Tier, ceiling.Reason = other.Tier, other.Reason
		}
	}

	moved := make([]part, len(short))
	for k, p := range short {
		if !p.confirmed && tierRank[p.Tier] < tierRank[ceiling.Tier] {
			p.Ticket = anchor.Ticket
			moved[k] = p
			continue
		}
		next := part{Block: ceiling.Block, confirmed: p.confirmed}
		next.Start, next.End = p.Start, p.End
		if folded && tierRank[p.Tier] < tierRank[next.Tier] {
			next.Tier = p.Tier
			for n := range into {
				if tierRank[p.Tier] < tierRank[into[n].Tier] {
					into[n].Tier = p.Tier
				}
			}
		}
		moved[k] = next
	}

	if target < i {
		return concatParts(into, moved)
	}
	return concatParts(moved, into)
}

// adjacentPart is the part of blocks[j] that touches blocks[i].
func adjacentPart(blocks []Block, i, j int) part {
	parts := blocks[j].parts
	if j < i {
		return parts[len(parts)-1]
	}
	return parts[0]
}

// expandParts replaces every block with a ticket by its parts, joining those
// of equal attribution and those of equal tier that are shorter than minBlock.
// A block without a ticket carries no staleness and stays as it is.
func expandParts(blocks []Block, minBlock time.Duration) []Block {
	var out []Block
	for _, b := range blocks {
		parts := b.parts
		b.parts = nil
		if b.Ticket == "" || len(parts) == 0 {
			out = append(out, b)
			continue
		}
		var pieces []Block
		for _, p := range parts {
			piece := p.Block
			piece.Ticket, piece.Folded, piece.parts = b.Ticket, nil, nil
			if n := len(pieces); n > 0 && sameAttribution(pieces[n-1], piece) {
				pieces[n-1].End = piece.End
				continue
			}
			pieces = append(pieces, piece)
		}
		for _, piece := range absorbSlivers(pieces, minBlock) {
			piece.Folded = clipFolds(b.Folded, piece.Start, piece.End)
			out = append(out, piece)
		}
	}
	return out
}

// absorbSlivers joins touching pieces of one tier when one of them is shorter
// than minBlock; the longer one gives the attribution. Only the reason or the
// context differs between such pieces, so no time changes its tier.
func absorbSlivers(pieces []Block, minBlock time.Duration) []Block {
	var out []Block
	for _, p := range pieces {
		n := len(out)
		if n == 0 || out[n-1].Tier != p.Tier || !out[n-1].End.Equal(p.Start) ||
			(out[n-1].Duration() >= minBlock && p.Duration() >= minBlock) {
			out = append(out, p)
			continue
		}
		longer := out[n-1]
		if p.Duration() > longer.Duration() {
			longer = p
		}
		longer.Start, longer.End = out[n-1].Start, p.End
		out[n-1] = longer
	}
	return out
}
