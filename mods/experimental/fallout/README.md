# Fallout

A small test mod. Every change from the base game is listed below. A random
figure written as `[pct, up, down]` is `pct + Random(up) - Random(down)`, held
to 0 to 100, where `Random(n)` is a whole number from 0 to n - 1.

## Units

| Unit | Setting | Base | This mod |
| --- | --- | --- | --- |
| Jet | Defense | 0 | 2 |
| Jet | Upkeep | 1.2 | 1.5 |
| Turret | Defense | 2 | 4 |

## Nuclear strike (same planet)

What a nuke does to the realm it hits.

| Effect | Base | This mod | Range |
| --- | --- | --- | --- |
| Regions turned to waste | `[7, 3, 3]` | `[5, 3, 3]` | 3-7% |
| Regions destroyed | none | `[2, 3, 3]` | 0-4% |
| Regions captured by the attacker, waste aside | none | `[1, 4, 4]` | 0-4% |
| People killed | none | `[2, 3, 3]` | 0-4% |
| Jets killed | none | `[2, 3, 3]` | 0-4% |
| Tanks killed | none | `[2, 3, 3]` | 0-4% |
| Carriers killed | none | `[2, 3, 3]` | 0-4% |
| Morale kept | all | 24/25 | 96% |

| Setting | Base | This mod |
| --- | --- | --- |
| Price per region of the target | 3,543 gold | 2,834 gold |
| Chance it fails (gold spent, nothing happens) | never | 1 in 5 |

The interplanetary nuke is unchanged.

## Waste

| Setting | Base | This mod |
| --- | --- | --- |
| Regions lost to waste each turn, as a percent of the realm's waste regions | none | 3% |

A realm with 1,000 waste regions loses 30 other regions to waste at the end of
each turn, whether the waste came from a same-planet or an interplanetary strike.

## Conventional attack (same planet)

The battle itself is unchanged. These effects are added after it.

When the attack wins, to the defender:

| Effect | Base | This mod | Range |
| --- | --- | --- | --- |
| Surviving units captured by the attacker, at random across types | none | `[2, 3, 3]` | 0-4% |

When the attack is repelled, to the attacker:

| Effect | Base | This mod | Range |
| --- | --- | --- | --- |
| Surviving attacking units captured by the defender, at random across types | none | `[2, 3, 3]` | 0-4% |
