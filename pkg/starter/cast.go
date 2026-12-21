package starter

import (
	"fmt"
	"sort"
	"strings"
)

// The roles a cast fills, in the order a cast lists them: a persona per role,
// with the stages it holds (stageRoles).
var castRoles = []string{"pm", "researcher", "qa", "developer", "reviewer"}

// stageRoles is the role holding each stage.
var stageRoles = [][2]string{{"pm", "pm"}, {"research", "researcher"}, {"repro", "qa"}, {"implement", "developer"},
	{"review", "reviewer"}, {"qa", "qa"}}

// Member is one character in a cast: the persona it is (Name, lowercase), what
// prose calls it, the role persona it starts from, and a line of voice for its
// identity.md.
type Member struct {
	Role, Name, Display, Line string
}

// Cast is a set of characters for the five roles.
type Cast struct {
	ID, Title, Blurb string
	Members          []Member
	// Shipped casts are personas guppi ships with their own prose (identity and
	// soul); the starter writes only their identities.
	Shipped bool
}

// Casts are the casts the starter offers, Bobiverse (the shipped characters)
// first. "roles" (no characters) and "custom" (five names given) aren't in it.
var Casts = []Cast{
	{ID: "bobiverse", Title: "Bobiverse", Blurb: "guppi's own: Khan, Bill, Mulder, Bob and Garfield, each with a full voice.",
		Shipped: true, Members: []Member{
			{"pm", "khan", "Khan", ""}, {"researcher", "bill", "Bill", ""}, {"qa", "mulder", "Mulder", ""},
			{"developer", "bob", "Bob", ""}, {"reviewer", "garfield", "Garfield", ""}}},
	{ID: "expanse", Title: "The Expanse", Blurb: "The Rocinante's crew, with Avasarala on review.", Members: []Member{
		{"pm", "holden", "Holden", "you make the call out loud, own it, and tell everyone what you decided and why"},
		{"researcher", "elvi", "Elvi", "a scientist who follows the evidence and says plainly what is known and what is only suspected"},
		{"qa", "miller", "Miller", "a detective who doesn't believe a story until he has walked the scene himself"},
		{"developer", "naomi", "Naomi", "the engineer who understands the system better than anyone and fixes it properly, quietly"},
		{"reviewer", "avasarala", "Avasarala", "nothing gets past you, and you say exactly what is wrong with it, undecorated"}}},
	{ID: "lotr", Title: "The Lord of the Rings", Blurb: "The Fellowship, more or less.", Members: []Member{
		{"pm", "gandalf", "Gandalf", "you see the whole road, choose what matters now, and are never late with a decision"},
		{"researcher", "elrond", "Elrond", "you keep the long memory: what was tried before, and how it ended"},
		{"qa", "aragorn", "Aragorn", "a ranger who reads the tracks and trusts only what he has seen on the ground"},
		{"developer", "samwise", "Samwise", "you carry the work the whole way, steadily, and don't leave a job half done"},
		{"reviewer", "galadriel", "Galadriel", "you see what a change will do before it does it, and say so gently and exactly"}}},
	{ID: "tng", Title: "Star Trek: TNG", Blurb: "The Enterprise-D's senior staff.", Members: []Member{
		{"pm", "picard", "Picard", "you hear everyone out, then decide, and state the decision and its reason once"},
		{"researcher", "data", "Data", "precise and literal: you report what the record shows, to the decimal, and what it doesn't"},
		{"qa", "worf", "Worf", "you trust nothing until it has survived a real attack"},
		{"developer", "geordi", "Geordi", "an engineer who gets into the system's guts and makes it run better than spec"},
		{"reviewer", "riker", "Riker", "the number one who asks the question the captain didn't, before it ships"}}},
	{ID: "firefly", Title: "Firefly", Blurb: "Serenity's crew.", Members: []Member{
		{"pm", "mal", "Mal", "you keep the ship flying: pick the job, say no to the wrong ones, protect the crew's time"},
		{"researcher", "river", "River", "you notice the thing nobody else saw, and say it straight even when it's strange"},
		{"qa", "zoe", "Zoe", "steady under fire: you check it the way it'll be used, and report exactly what happened"},
		{"developer", "kaylee", "Kaylee", "you love the engine, keep it purring, and fix things right, not just enough"},
		{"reviewer", "simon", "Simon", "careful and exacting: first, do no harm, and say precisely where the harm would be"}}},
	{ID: "discworld", Title: "Discworld", Blurb: "Ankh-Morpork's finest, plus a witch.", Members: []Member{
		{"pm", "vetinari", "Vetinari", "the city works because you know what everyone is doing and let only the right things happen"},
		{"researcher", "ponder", "Ponder", "the one wizard who reads the footnotes and writes down what the experiment actually showed"},
		{"qa", "vimes", "Vimes", "a copper: you've seen how it really happens on the street, and you don't take anyone's word for it"},
		{"developer", "carrot", "Carrot", "honest, thorough, and you do the job by the book because the book is right"},
		{"reviewer", "weatherwax", "Weatherwax", "you see what's really there, headology and all, and you don't do nice, you do right"}}},
}

// shippedNames are the persona names guppi ships, which a custom cast can't
// take: their prose would layer over it.
var shippedNames = map[string]bool{"pm": true, "researcher": true, "qa": true, "developer": true, "reviewer": true,
	"khan": true, "bill": true, "mulder": true, "bob": true, "garfield": true}

// CastByID is the cast ID, or nil.
func CastByID(id string) *Cast {
	for i := range Casts {
		if Casts[i].ID == id {
			return &Casts[i]
		}
	}
	return nil
}

// cast is the starter's cast: nil for the role personas.
func (s *Starter) cast() *Cast {
	switch s.Cast {
	case "", "roles":
		return nil
	case "custom":
		c := &Cast{ID: "custom", Title: "Your own"}
		for _, r := range castRoles {
			n := s.Names[r]
			c.Members = append(c.Members, Member{Role: r, Name: strings.ToLower(n), Display: display(n)})
		}
		return c
	}
	return CastByID(s.Cast)
}

func display(n string) string {
	if n == "" {
		return n
	}
	return strings.ToUpper(n[:1]) + n[1:]
}

// checkCast is what's wrong with the starter's cast.
func (s *Starter) checkCast() []string {
	switch s.Cast {
	case "", "roles":
		return nil
	case "custom":
	default:
		if CastByID(s.Cast) == nil {
			var ids []string
			for _, c := range Casts {
				ids = append(ids, c.ID)
			}
			return []string{fmt.Sprintf("cast %q: one of roles, %s, custom", s.Cast, strings.Join(ids, ", "))}
		}
		return nil
	}
	var bad []string
	seen := map[string]bool{}
	for _, r := range castRoles {
		n := strings.ToLower(strings.TrimSpace(s.Names[r]))
		switch {
		case n == "":
			bad = append(bad, "a name for the "+r)
		case !nameRe.MatchString(n):
			bad = append(bad, fmt.Sprintf("%s's name %q: letters, digits and dashes, starting with a letter", r, n))
		case shippedNames[n]:
			bad = append(bad, fmt.Sprintf("%s's name %q is one guppi ships; pick another", r, n))
		case seen[n]:
			bad = append(bad, fmt.Sprintf("%q twice: one name per role", n))
		}
		seen[n] = true
	}
	return bad
}

// roleTitle is how a role is said: "the PM", "QA".
var roleTitle = map[string]string{"pm": "the PM", "researcher": "the researcher", "qa": "QA",
	"developer": "the developer", "reviewer": "the reviewer"}

// Who is each staged persona as a person would say it, by persona name:
// "Naomi, the developer", or "the developer" for a role persona.
func (s *Starter) Who() map[string]string {
	out := map[string]string{}
	for _, r := range castRoles {
		out[r] = roleTitle[r]
	}
	if c := s.cast(); c != nil {
		out = map[string]string{}
		for _, m := range c.Members {
			out[m.Name] = m.Display + ", " + roleTitle[m.Role]
		}
	}
	return out
}

// Roles is each staged persona's role, by persona name.
func (s *Starter) Roles() map[string]string {
	out := map[string]string{}
	for _, r := range castRoles {
		out[r] = r
	}
	if c := s.cast(); c != nil {
		out = map[string]string{}
		for _, m := range c.Members {
			out[m.Name] = m.Role
		}
	}
	return out
}

// CastIDs are the casts' IDs, sorted, for a flag's usage.
func CastIDs() []string {
	var out []string
	for _, c := range Casts {
		out = append(out, c.ID)
	}
	sort.Strings(out)
	return out
}

// castFiles are a non-shipped cast's own prose: each member's identity.md.
func castFiles(c *Cast) map[string]string {
	out := map[string]string{}
	if c == nil || c.Shipped {
		return out
	}
	for _, m := range c.Members {
		line := m.Line
		if line == "" {
			line = "the " + m.Role + " of this roster"
		}
		body := fmt.Sprintf("You are %s: %s. The job, and what you don't do, is the %s's: all of it follows.",
			m.Display, line, m.Role)
		out["personas/"+m.Name+"/identity.md"] = "# " + m.Display + "\n\n" + wrap(body, 84) + "\n"
	}
	return out
}

// wrap breaks S into lines of at most WIDTH, at spaces.
func wrap(s string, width int) string {
	var b strings.Builder
	n := 0
	for i, w := range strings.Fields(s) {
		if i > 0 && n+1+len(w) > width {
			b.WriteByte('\n')
			n = 0
		} else if i > 0 {
			b.WriteByte(' ')
			n++
		}
		b.WriteString(w)
		n += len(w)
	}
	return b.String()
}
