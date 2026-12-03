interface SearchHero {
  bid: number;
  initialStar: number;
  stars: Record<number, number[]>;
}

interface SearchSlot {
  bid: number;
  name: string;
}

export function heroSkillGrades(heroes: SearchHero[]) {
  const byHero = new Map<number, Map<number, number>>();
  for (const hero of heroes) {
    const grades = new Map<number, number>();
    for (const star of Object.keys(hero.stars)
      .map(Number)
      .sort((a, b) => a - b)) {
      for (const id of hero.stars[star]) {
        if (!grades.has(id) || star === hero.initialStar) grades.set(id, star);
      }
    }
    byHero.set(hero.bid, grades);
  }
  return byHero;
}

export function searchHeroSkills(
  byHero: Map<number, Map<number, number>>,
  slots: SearchSlot[],
  displayName: (id: number) => string,
  query: string
) {
  const needle = query.trim().toLowerCase();
  const matches = new Map<number, number[]>();
  if (!needle) return matches;
  const ids = new Set(
    slots
      .filter(
        s =>
          String(s.bid).includes(needle) ||
          s.name.toLowerCase().includes(needle) ||
          displayName(s.bid).toLowerCase().includes(needle)
      )
      .map(s => s.bid)
  );
  for (const [hero, grades] of byHero) {
    const found = [...grades.keys()].filter(id => ids.has(id));
    if (found.length) matches.set(hero, found);
  }
  return matches;
}
