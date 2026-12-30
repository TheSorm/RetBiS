//go:build with_db

package main

import (
	"fmt"
	"log"
	"time"

	"github.com/wowsims/forever/sim/core"
	"github.com/wowsims/forever/sim/core/proto"
	"google.golang.org/protobuf/encoding/protojson"
	goproto "google.golang.org/protobuf/proto"
)

// A boss fought as several creatures that come and go (Sylvestris Dusksong and her hippogryph), from the fights file's
// targets. The raid stays on its target until that one leaves, then takes the first in the list that is up; areas reach
// every one that is up. The one at the pull comes first: the prepull casts at the first target, and fails with it down. Their times are shares of the fight, since health starts the boss's phases, so they move with the
// kill time and with each iteration's length.
type bossTarget struct {
	NPC     int32       `json:"npc"`
	Name    string      `json:"name"`
	MobType string      `json:"mob_type"`
	Family  string      `json:"family"`
	Up      []bossPhase `json:"up"`
}

type bossPhase struct {
	From    float64  `json:"from"`    // shares of the fight, 0 to 1
	To      float64  `json:"to"`      // 1 is the fight's end
	Debuffs *float64 `json:"debuffs"` // seconds until the raid's debuffs are on; without it they stay off
}

// The boss's targets, each a copy of t.
func phaseTargets(t *proto.Target, f bossFight) []*proto.Target {
	var out []*proto.Target
	for _, bt := range f.Targets {
		c := goproto.Clone(t).(*proto.Target)
		c.Id, c.Name = bt.NPC, bt.Name
		c.MobType, c.CreatureFamily = mobType(f.Name, bt.MobType), creatureFamily(f.Name, bt.Family)
		// The phases travel in the target's inputs, so they are part of the sim's cache key.
		c.TargetInputs = nil
		last := 0.0
		for _, p := range bt.Up {
			if p.From < last || p.To <= p.From || p.To > 1 {
				log.Fatalf("%s: %s is up from %v to %v, after %v", f.Name, bt.Name, p.From, p.To, last)
			}
			last = p.To
			debuffs := -1.0
			if p.Debuffs != nil {
				debuffs = *p.Debuffs
			}
			for _, v := range []float64{p.From, p.To, debuffs} {
				c.TargetInputs = append(c.TargetInputs, &proto.TargetInput{InputType: proto.InputType_Number, NumberValue: v})
			}
		}
		out = append(out, c)
	}
	return out
}

// The spells of the assigned judgement: the Judgement cast and the debuff Seal of the Crusader's judgement leaves.
const (
	judgementSpell        = 20271
	judgementCrusaderAura = 20303
)

// Has the rotation put its Judgement of the Crusader on a new target too, which it does itself at the pull only. Both
// Retribution Paladins of the 2026-12-30 log judged Stormwraith anew as it landed.
func judgeAgain(s *proto.IndividualSimSettings) {
	rot := s.Player.Rotation
	for _, g := range rot.Groups {
		if g.Name != "Cast assigned judgement" {
			continue
		}
		seal := goproto.Clone(g.Actions[0].Action).(*proto.APLAction)
		id := seal.GetCastSpell().GetSpellId()
		var cond proto.APLValue
		must(protojson.Unmarshal([]byte(fmt.Sprintf(`{"and":{"vals":[
			{"auraIsInactive":{"sourceUnit":{"type":"CurrentTarget"},"auraId":{"spellId":%d}}},
			{"auraIsInactive":{"auraId":%s}},
			{"cmp":{"op":"OpLe","lhs":{"spellTimeToReady":{"spellId":{"spellId":%d}}},"rhs":{"const":{"val":"1.5s"}}}}]}}`,
			judgementCrusaderAura, protojson.Format(id), judgementSpell)), &cond))
		if seal.Condition != nil {
			seal.Condition = &proto.APLValue{Value: &proto.APLValue_And{And: &proto.APLValueAnd{Vals: []*proto.APLValue{seal.Condition, &cond}}}}
		} else {
			seal.Condition = &cond
		}
		rot.PriorityList = append([]*proto.APLListItem{{Action: seal}}, rot.PriorityList...)
		return
	}
	log.Fatal("the rotation has no group for its assigned judgement")
}

// Has the sim run the phases of every target in the fights file. It picks a target's AI by the creature's id.
func registerPhases(file bossFile) {
	for _, raid := range file.Raids {
		for _, f := range raid.Bosses {
			for _, bt := range f.Targets {
				if core.GetPresetTargetWithID(bt.NPC) != nil {
					log.Fatalf("%s: the sim has its own target %d", f.Name, bt.NPC)
				}
				phased[bt.NPC] = true
				core.AddPresetTarget(&core.PresetTarget{
					PathPrefix: "RetBIS",
					Config:     &proto.Target{Id: bt.NPC, Name: bt.Name, Level: 63},
					AI:         func() core.TargetAI { return &phaseAI{} },
				})
			}
		}
	}
}

// The creatures registerPhases gave phases.
var phased = map[int32]bool{}

type phaseAI struct {
	target *core.Target
	inputs []*proto.TargetInput
}

func (ai *phaseAI) Initialize(target *core.Target, config *proto.Target) {
	ai.target, ai.inputs = target, config.TargetInputs
}

func (ai *phaseAI) Reset(sim *core.Simulation) {
	if len(ai.inputs) == 0 || ai.inputs[0].NumberValue > 0 {
		ai.target.Disable(sim, true)
		ai.target.DisableRaidDebuffs(sim)
	}
	at := func(share float64) time.Duration { return time.Duration(share * float64(sim.Duration)) }
	for i := 0; i+2 < len(ai.inputs); i += 3 {
		from, to, debuffs := ai.inputs[i].NumberValue, ai.inputs[i+1].NumberValue, ai.inputs[i+2].NumberValue
		if from > 0 {
			sim.RunAt(at(from), core.ActionPriorityDOT, func(sim *core.Simulation) {
				ai.target.Enable(sim)
				sim.Encounter.ScheduleAddRaidDebuffs(sim, ai.target, debuffs >= 0, core.DurationFromSeconds(debuffs), 0)
			})
		}
		if to < 1 {
			// It leaves alive, so no on-kill effect runs.
			sim.RunAt(at(to), core.ActionPriorityDOT, func(sim *core.Simulation) {
				ai.target.Disable(sim, true)
				ai.target.DisableRaidDebuffs(sim)
			})
		}
	}
}

func (ai *phaseAI) ExecuteCustomRotation(sim *core.Simulation) {
	ai.target.ExtendGCDUntil(sim, sim.CurrentTime+core.BossGCD)
}
