package backend

import (
	"maps"
	"slices"

	"github.com/NONERUN/zapman/internal/spec"
)

// LoadCatalogInfo reads the strategies and the games of the catalog folder
// dir. A strategy supports an engine when spec.Build gives the argv of the
// strategy for that engine. The function only reads the catalog.
func LoadCatalogInfo(dir string) ([]StrategyInfo, []GameInfo, error) {
	cat, err := spec.LoadCatalog(dir, "")
	if err != nil {
		return nil, nil, err
	}
	names, err := cat.StrategyKeys()
	if err != nil {
		return nil, nil, err
	}
	var list []StrategyInfo
	for _, name := range names {
		st, err := cat.Strategy(name)
		if err != nil {
			return nil, nil, err
		}
		info := StrategyInfo{Name: name}
		for _, e := range []spec.Engine{spec.Winws, spec.Winws2} {
			if _, err := spec.Build(st, nil, e, spec.Paths{}, spec.GameFilter{TCP: "12", UDP: "12"}); err == nil {
				info.Engines = append(info.Engines, e)
			}
		}
		list = append(list, info)
	}
	return list, GameInfos(cat), nil
}

// GameInfos gives the game modules of the catalog, in build order.
func GameInfos(cat *spec.Catalog) []GameInfo {
	games := make([]GameInfo, 0, len(cat.Games))
	for _, g := range cat.Games {
		info := GameInfo{ID: g.ID, Title: g.Title, About: maps.Clone(g.About), UserLists: g.UserLists()}
		if g.Updater != nil {
			info.Updater = g.Updater.Kind
		}
		for _, id := range slices.Sorted(maps.Keys(g.Options)) {
			o := g.Options[id]
			info.Options = append(info.Options, GameOptionInfo{
				ID: id, Title: maps.Clone(o.Title), About: maps.Clone(o.About), Default: o.Default,
			})
		}
		games = append(games, info)
	}
	return games
}

// GameOverrides gives only the option values of opts that are not the
// defaults of games. It removes a game and an option that are not in games:
// a save of the settings removes them from the file (UnknownGames). The
// result is nil when all values are the defaults.
func GameOverrides(games []GameInfo, opts map[string]map[string]bool) map[string]map[string]bool {
	var out map[string]map[string]bool
	for _, id := range slices.Sorted(maps.Keys(opts)) {
		i := slices.IndexFunc(games, func(g GameInfo) bool { return g.ID == id })
		if i < 0 {
			continue
		}
		for _, name := range slices.Sorted(maps.Keys(opts[id])) {
			j := slices.IndexFunc(games[i].Options, func(o GameOptionInfo) bool { return o.ID == name })
			if j < 0 {
				continue
			}
			if v := opts[id][name]; v != games[i].Options[j].Default {
				if out == nil {
					out = map[string]map[string]bool{}
				}
				if out[id] == nil {
					out[id] = map[string]bool{}
				}
				out[id][name] = v
			}
		}
	}
	return out
}

// UnknownGames gives the games of s.Games and s.GameOptions that are not in
// games ("id"), and the options that a game of games does not have
// ("id/option"), sorted, each one time. The build skips them, and
// GameOverrides removes them.
func UnknownGames(games []GameInfo, s Settings) []string {
	var out []string
	known := func(id string) int { return slices.IndexFunc(games, func(g GameInfo) bool { return g.ID == id }) }
	for _, id := range s.Games {
		if known(id) < 0 {
			out = append(out, id)
		}
	}
	for id, vals := range s.GameOptions {
		i := known(id)
		if i < 0 {
			out = append(out, id)
			continue
		}
		for name := range vals {
			if !slices.ContainsFunc(games[i].Options, func(o GameOptionInfo) bool { return o.ID == name }) {
				out = append(out, id+"/"+name)
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// KnownGames gives ids without the games that are not in games.
func KnownGames(games []GameInfo, ids []string) []string {
	return slices.DeleteFunc(slices.Clone(ids), func(id string) bool {
		return !slices.ContainsFunc(games, func(g GameInfo) bool { return g.ID == id })
	})
}

// CloneGameOptions gives a deep copy of the option values.
func CloneGameOptions(opts map[string]map[string]bool) map[string]map[string]bool {
	if opts == nil {
		return nil
	}
	out := make(map[string]map[string]bool, len(opts))
	for id, v := range opts {
		out[id] = maps.Clone(v)
	}
	return out
}
