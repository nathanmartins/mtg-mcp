# Tools, resources and prompts

## Tools (AI-Callable Functions)

### Formats

These tools take an optional `format`. It defaults to `commander`; any other format must be one the data source supports.
A different value is rejected with the list of accepted ones.

| Tool | Accepted formats |
| ---- | ---------------- |
| `check_commander_legality`, `get_banned_list` | All known formats (Scryfall) |
| `search_combos` | `standard`, `pioneer`, `modern`, `legacy`, `vintage`, `pauper`, `commander`, `predh`, `oathbreaker`, `brawl`, `alchemy`, `premodern` |
| `search_archidekt_decks` | All known formats except `oldschool` |
| `search_moxfield_decks` | All known formats |
| `validate_deck`, `analyze_deck` | `commander`, `paupercommander` and every format without a commander except `gladiator` |

Known formats: `standard`, `pioneer`, `modern`, `legacy`, `vintage`, `pauper`, `commander`, `paupercommander`, `duel`,
`predh`, `oathbreaker`, `tlr` (Tiny Leaders), `brawl`, `standardbrawl`, `historic`, `timeless`, `alchemy`, `gladiator`,
`premodern`, `oldschool`, `penny` and `future`.

### Scryfall Card Data (11 tools)

1. **search_cards** – Search for MTG cards using Scryfall search syntax
    - Supports advanced queries (colors, types, abilities, community tags such as `otag:counter-doubler`, etc.)
    - Returns up to 50 results with full card details
    - Includes Commander legality status

2. **get_card_details** – Get detailed information about a specific card
    - Oracle text and rules
    - Mana cost, type, power/toughness
    - Color identity
    - Game Changer status
    - Format legalities across all formats
    - Artist and set information
    - Takes partial names (see [Partial card names](#partial-card-names))

3. **check_commander_legality** – Check if a card is legal in Commander or any other format
    - Optional `format` (default `commander`; see [Formats](#formats))
    - Shows legality status across all formats
    - Clear indication of banned/restricted/legal/not legal status
    - For `paupercommander`, also whether the card can be the commander (see [Pauper Commander](#pauper-commander))

4. **get_card_rulings** – Get official card rulings and clarifications
    - Official WotC rulings
    - Dates and sources for each ruling
    - Comprehensive rules clarifications

5. **get_card_price** – Get current card pricing
    - USD and EUR prices from Scryfall
    - **BRL (Brazilian Real) pricing** via real-time currency conversion
    - Supports both regular and foil versions
    - Optional set-specific pricing

6. **get_banned_list** – Get the current banned list of Commander or any other format
    - Optional `format` (default `commander`; see [Formats](#formats))
    - Real-time data from Scryfall
    - Complete list with card names, however long
    - Restricted cards listed separately: one copy per deck in Vintage, Old School and Timeless,
      not allowed as the commander in Duel Commander and Tiny Leaders
    - Shows Scryfall's data unfiltered, so some lists include stickers, conspiracies and similar cards

7. **validate_deck** – Validate a Commander deck, or a deck of a format without a commander such as Pauper
    - Optional `format` (default `commander`; see [Formats](#formats) and [Other formats](#other-formats)).
      Without it, a linked deck is checked by its own format on the site
    - 100-card deck size check; commanders that the decklist repeats are counted separately
    - Commander eligibility (rule 903.3) and legality check
    - Two commanders via the optional `partner` parameter (98 cards plus both, in either order): Partner,
      Partner with, Partner variants such as Friends forever, Choose a Background and Doctor's companion (rule 702.124)
    - Singleton rule, exempting basic lands (including Snow-Covered) and cards like Relentless Rats
    - Every card checked against the color identity (combined for two commanders) and the Commander banned list
    - Flags names Scryfall does not recognize
    - Looks cards up in batches of 75, so a full deck costs two Scryfall requests
    - Supports JSON array or text format decklists, or a deck link (see [Deck links](#deck-links))

8. **get_card_image** – Get a card's image, localized by language
    - Language-specific printing with English fallback
    - Selectable size (small, normal, large, png, art_crop, border_crop)
    - Renders inline in MCP Apps hosts via a `ui://mtg-card` widget
    - Returns the printing and the image links as text and as structured data, never the image data itself

9. **get_game_changers** – Get the current Commander Game Changers list
    - Real-time data from Scryfall, with the total count
    - Optional color identity filter (e.g. `WU`, or `C` for colorless)

10. **show_cards** – Show pictures of one or more cards, such as a combo, a list of suggestions or a deck
    - Takes up to 100 different cards by exact name, with quantities such as `9 Island`
    - Shows the mana costs; optionally groups the cards by type, sorted by mana value, with the commander on top
    - MCP Apps hosts draw one view: hovering, focusing or tapping a name shows the complete card
    - Double-faced cards show both faces
    - Beside the card, the view lists its other printings and artworks with set, year, foil and price
    - A switch changes the list between mana costs, shown first, and prices
    - A menu sorts the list, or each group, by name, mana value or price, the most expensive card first
    - Prices are those of the shown printing: Cardmarket in euros in Europe, TCGplayer in US dollars elsewhere
    - A printing without a price there shows the one of the other marketplace in its own currency, never converted
    - Only foil or etched prices, where a printing has no others, are marked as such
    - A button copies the card as `Name (SET) number`, the notation of decklists
    - Below the price, the view names the cheapest copy of all printings and finishes; a click shows that printing
    - Copies that are not legal in tournaments, such as gold-bordered or oversized cards, do not count as cheapest
    - `price_market` (`cardmarket` or `tcgplayer`) sets the marketplace for one call, if the user asks for it
    - Other clients get links to the card pages and pictures, with the prices in both currencies;
      if a marketplace is set, they get only its prices where it has any

11. **get_card_printings** – List the printings of one card, those with the same artwork side by side
    - Called by the `show_cards` view when a card is selected; marked as hidden from the model
    - Takes a Scryfall oracle ID; returns at most the 175 newest printings
    - Names the lowest price in both currencies among these printings

### Moxfield Integration (3 tools)

1. **get_moxfield_deck** – Fetch the complete deck from Moxfield
    - Accepts deck URL or public ID
    - Full decklist with card types organized
    - Deck metadata (views, likes, comments, author)
    - Commanders, mainboard, sideboard, maybeboard
    - Last updated timestamp

2. **get_moxfield_user_decks** – Get user's deck list from Moxfield
    - List all decks for a Moxfield user
    - Up to 100 decks per page (`page_size`, default 20); `page` gets the later ones
    - Deck summaries with views and likes
    - Format and public URL for each deck

3. **search_moxfield_decks** – Search Moxfield for decks by commander, or by card in formats without a commander
    - Optional `format` (default `commander`; see [Formats](#formats)) and `card`, which combine as follows:
        - Formats with a commander (`commander`, `paupercommander`, `duel`, `predh`, `oathbreaker`, `tlr`, `brawl`,
          `standardbrawl`): `commander` is required, `card` is an optional extra filter
        - All other formats: `card` is required instead, and `commander` is rejected
    - Moxfield's own format names, such as `pauperEdh`, are rejected with the name to use instead.
      Moxfield calls Standard Brawl `brawl` and Brawl `historicBrawl`; the tool takes `standardbrawl` and `brawl`
    - Optional `sort` (`updated`, `created`, `views`, `likes`, `comments`, `relevance`;
      default `views`) and `sort_direction` (`asc`/`desc`; default `desc`)
    - Returns deck metadata with views, likes, and URLs
    - Moxfield's search finds a card in the main deck or sideboard, not in the maybeboard.
      In formats without a commander that filter is the whole search: one request, no deck is fetched,
      and `limit` takes up to 100 decks per `page`
    - Moxfield's API cannot filter by commander, so commander results are verified per deck:
      candidates come from a card-name search for the commander and each one is fetched to confirm its
      commander zone, and that `card` is in the main deck, sideboard or command zone (max 20 checks per call)
    - With a commander, `limit` counts verified decks (default 10, max 20 — the per-call verification budget)
      and `page` is the 1-based page of *candidate* decks searched, so a page may verify no decks
      while a later page verifies many
    - Verification stops as soon as `limit` decks are confirmed, so the remaining
      candidates on that page are never examined and paging skips them — the next page
      resumes after the whole candidate page. The output states how many candidates
      were left unexamined
    - Output reports how many candidates were checked, how many could not be fetched,
      and flags incomplete verification when a deck read fails, the 30 s verification
      budget expires, or Moxfield rate-limits the run
    - Moxfield reports `totalResults` as a saturated `10000` for any broad card-name
      search, so the output shows it as `10000+ card-name matches — upstream cap, real
      total unknown` instead of echoing a fabricated count and page depth

### Archidekt Integration (3 tools)

1. **get_archidekt_deck** – Fetch a complete deck from Archidekt
    - Accepts deck URL or numeric ID (e.g., `https://archidekt.com/decks/12345` or `12345`)
    - Full decklist organised by a card type
    - Commander(s) identified via the premier category flag
    - Deck metadata (format, owner, views, EDH bracket, last updated)
    - Direct link back to the Archidekt deck page
    - Optional `lands_only` flag — returns only land cards, ideal for landbase comparisons
      without the token overhead of a full decklist

2. **get_archidekt_user_decks** – Get a user's public decks from Archidekt
    - List all public decks for any Archidekt username
    - Paginated results with direct deck URLs
    - Format name, view count, and last-updated date for each deck

3. **search_archidekt_decks** – Search public decks by commander name, or by card in formats without a commander
    - Required `commander` parameter (card name, e.g. `"Atraxa, Praetors' Voice"`)
    - Optional `bracket` filter (1–5; omit to search all brackets)
    - Optional `sort` (`views`, `updated`, `created`, `price`, `size`; default `views`)
      and `sort_direction` (`asc`/`desc`; default `desc`)
    - Optional filters: `colors` (e.g. `WU`), `deck_size` (exact card count),
      `author` (Archidekt username), `name` (deck-name substring)
    - Optional `format` (default `commander`; see [Formats](#formats)) and `card`, which combine as follows:
        - Formats with a commander (`commander`, `paupercommander`, `duel`, `predh`, `oathbreaker`, `tlr`, `brawl`,
          `standardbrawl`): `commander` is required, `card` is an optional extra filter
        - All other formats: `card` is required instead, and `commander` is rejected
        - `bracket` is rejected outside `commander`
    - `commander` and `card` take the full card name; double-faced cards need both faces
      (`"Delver of Secrets // Insectile Aberration"`)
    - Pagination via `page` (1-based, max 1000 — Archidekt's count saturates at 1000, so
      nothing is reachable beyond it) and `limit` (default 10, max 60)
    - Invalid sort or out-of-range values return an explicit error instead of a silent fallback
    - Each result includes deck name, author, view count, EDH bracket, last updated, and direct URL

### Comprehensive Rules (3 tools)

1. **get_rule** - Get a specific Comprehensive Rule by number (e.g. `702.19`), including its subrules.

2. **search_rules** - Search the Comprehensive Rules text by keyword (default 10 results, max 20).

3. **get_glossary_term** - Get a Comprehensive Rules glossary definition by term.

### EDHREC Meta Data (5 tools)

1. **get_edhrec_recommendations** – Get EDHREC recommendations for a commander
    - High-synergy cards with synergy scores
    - Most popular cards by inclusion rate
    - New cards trending for the commander
    - Card categories (creatures, instants, artifacts, etc.)
    - Deck count and meta-statistics
    - Salt scores for controversial cards
    - Optional `partner` for a second commander; the two names work in either order
    - Optional `theme` (an EDHREC theme slug such as `infect`; the unfiltered response lists them)
    - Optional `price_tier` (`budget` or `expensive`)
    - Without `theme` and `price_tier`, it adds the five official brackets and their limits for building a deck

2. **get_edhrec_combos** – Get popular combos for color combinations
    - Commander combos by color only; to search by card, result or another format, use `search_combos`
    - Combo cards and prerequisites
    - Combo results (e.g., "Infinite mana", "Win the game")
    - Usage statistics and percentages
    - Ranked by popularity
    - Colors as WUBRG letters in any order (`wu`, `UW`, `c` for colorless) or EDHREC names (`azorius`, `esper`)

3. **get_edhrec_set_cards** – Get the Commander-relevant cards of a Magic set
    - New commanders the set introduced, with their deck counts
    - The set's cards with the share of eligible decks playing them
    - Takes the short lowercase set code (`blb`, `c21`); full set names are not accepted

4. **get_edhrec_top_cards** – Format-wide Commander rankings from EDHREC
    - Saltiest cards, Game Changers, most played cards of the past week/month/two years
    - Top cards by card type (creatures, equipment, utility lands, …)
    - Top cards of exactly one colour identity (letters such as `wu`, names such as `azorius`, or `multicolor`)
    - Covers EDHREC's first page, at most 100 cards per list; the output says when EDHREC links further ones

5. **get_edhrec_top_commanders** – Most played commanders on EDHREC
    - Over the past week, month or two years
    - Among the commanders of one colour identity (letters such as `wu`, or names such as `azorius`)
    - Covers EDHREC's first page, at most 100 commanders; the output says when EDHREC links further ones

### Commander Spellbook Combos (3 tools)

Unlike `get_edhrec_combos`, which ranks the popular Commander combos of a color combination, these tools show
how each combo works and can search by card, result and format.
The name of each combo links to its Commander Spellbook page.

1. **search_combos** – Find combos by any mix of cards, result, color identity and format
    - Needs at least one of `cards`, `result`, `color_identity` and `format`
    - Cards, result, prerequisites, mana needed and steps of each combo
    - Color identity, number of EDHREC decks and Spellbook's own power tag
    - Optional `color_identity` filter (e.g. `UB`, or `C` for colorless)
    - Optional `result`: words the result must contain (e.g. `infinite`, `infinite mana`)
    - Optional `max_cards` (e.g. `2` for two-card combos)
    - Optional `limit` (default 5, max 20) and `offset` for the next page; the output states how many combos matched
    - Matches exact names first (either face of a double-faced card), then partial names, and says which it did
    - Only lists combos whose named cards are legal in the `format` (default `commander`; see [Formats](#formats))
    - Says when a combo has an open slot such as "Persist Creature", where the chosen card must be checked
    - Popularity always counts Commander decks, whatever the `format`

2. **find_deck_combos** – Find the combos in a deck
    - `commander` and `decklist` (same formats as `validate_deck`), optional `partner` for a second commander
    - Or `deck_url` instead of all three (see [Deck links](#deck-links))
    - Combos the deck already contains, and combos one card short with the missing card named
    - One-card-short combos within the commanders' color identity are listed apart from those needing more colors
    - Optional `limit` per group (default 10, max 50); the rest is counted
    - Lists the names Commander Spellbook does not recognize. Double-faced cards may be given by one face;
      Scryfall supplies the full name

3. **estimate_bracket** – Estimate a deck's Commander bracket
    - Takes the same deck arguments as `find_deck_combos`, including `deck_url`
    - Lowest official bracket the deck fits, by the limits Wizards announced on December 14, 2026
    - Reasons: Game Changers, mass land denial, extra turns, banned cards and two-card combos
    - Permanent fast mana among the Game Changers, by the cards the announcement lists:
      none in brackets 1-3, at most three in bracket 4
    - Also shows Commander Spellbook's own tag (e.g. `Ruthless`), an older scale that is not an official bracket
    - Optional `limit` for the combos shown (default 10, max 50); the rest is counted
    - An automatic estimate from cards and combos, not an official rating

### Card tags (2 tools)

These tools use Scryfall's [community tags](https://scryfall.com/docs/tagger-tags), which group cards by what they do.
Volunteers maintain the tags, so they may be incomplete; the output says so.

1. **find_card_tags** – Find the name of a tag
    - `theme` searches tag names, aliases and descriptions (e.g. `counters`, `sacrifice`)
    - Or `name` lists the tags of one card, the most specific first
    - Shows how many cards each tag covers, and its description if there is one
    - Optional `limit` (default 15, max 50); further tags are listed by name
    - The tag list (about 6 MB) is downloaded on first use and kept in memory for a day

2. **suggest_cards_by_tag** – Suggest cards with a tag for a deck
    - Required `tag` (e.g. `counter-doubler`); an unknown tag is an error that names similar ones
    - Color identity from `commander` (and `partner`), from `deck_url` (see [Deck links](#deck-links)),
      or from `color_identity` (e.g. `WU`, or `C` for colorless)
    - Cards in `decklist` or the linked deck are not suggested again, but named as already in the deck
    - Only cards legal in Commander, most played first by EDHREC rank over all decks
    - Optional `limit` (default 10, max 50)
    - Links to the same search on Scryfall

### Deck analysis (1 tool)

1. **analyze_deck** – Stats for a deck and up to 10 tips, the most important first
    - Takes the same deck arguments as `validate_deck`, including `deck_url`, `format` and `sideboard`.
      Without `format`, a linked deck is analyzed by its own format if the tool knows it, otherwise as a Commander deck
    - Optional `turn` (default 4) for the odds of mana screw (two land drops behind) and flood (three lands ahead)
    - The chance to cast each card on curve, that is by the turn of its mana value:
        - It counts all colors of the cost at once: every pip needs a land of its own that makes the color.
          The chance is computed exactly from the lands of the deck, not by random samples
        - The card itself is one of the cards seen by that turn, so one fewer can be a land.
          This does not apply to a commander, which need not be drawn
        - Hybrid pips such as `{W/U}` and colorless `{C}` count as well.
          Phyrexian pips and `{2/W}` do not, since they can be paid without the color
        - Cards whose colors lower the chance by 15 points or more, compared with the lands alone, are flagged
        - The tips name the color that holds these cards back the most.
          If several do so about equally, the tips recommend lands that make two or more of them
        - Ramp and mulligans are not counted; lands that enter tapped are
    - Prices:
        - Optional `price_market`: `cardmarket` in euros or `tcgplayer` in US dollars.
          Without it, the `--price-market` setting decides. If that is not set either, the output shows both totals,
          because the server does not know the user's region
        - Prices are never converted, and those of the two marketplaces are never added up
        - The output counts and names cards without a price in the currency; they are not part of the total
        - The five standard basic lands count as free. Snow-covered basics and Wastes keep their price
        - A foil or etched price is used only for a printing without a nonfoil one, and is marked as such
        - Prices are Scryfall's estimates for one printing of each card, without shipping
    - Optional `budget` for the whole deck, with the commanders or the sideboard, in the currency of the marketplace:
        - It needs `price_market`, unless the server sets one; otherwise the currency would be a guess
        - The output compares the total with the budget and says which prices are unknown
        - Over budget, a tip names up to five of the most expensive cards to replace, and how many of them are enough.
          Commanders, basic lands and protected cards are not named
        - All suggested cards together fit the money left. Over budget, that is the money left once the cards
          that are enough are gone; if all named cards are not enough, nothing is suggested
        - Cards without a known price are not suggested. The missing card of a combo has one only if it is
          among the commander's popular cards, since prices cost no additional request
    - Optional `protected_cards`, one name per line or a JSON array:
        - They are never named as cards to cut, swap or replace
        - If the target bracket leaves no other choice, the tip still names them, marked as protected
        - A double-faced card is found by its full name or its front face
        - Names that are not in the deck are reported
    - Commander:
        - Optional `bracket` (1–5) to aim at; by default the lowest bracket the deck fits now,
          as `estimate_bracket` finds it
        - Stats: mana curve and average mana value, land count, lands that enter tapped,
          lands making each color against the colored pips, opening hand odds and the price
        - The chance to cast each commander on curve for the first time, without commander tax.
          Commanders of mana value 7 or more are left out: they rarely come from the land drops alone
        - The odds to cast on curve take into account that a land that always enters tapped cannot pay on the turn
          it is played. Lands that may enter untapped count as untapped. The output says how much the tapped lands cost.
          Evolving Wilds and other lands that fetch a tapped land count as tapped
        - Card roles from Scryfall's community tags: ramp, card draw, spot removal, board wipes, counterspells,
          tutors and protection, against rough targets for the bracket. The output says they are guidance
        - Tips: what keeps the deck out of the target bracket, too few or too many lands, colors with too few
          sources, roles below target, lands that enter tapped, popular EDHREC cards for the commander that the
          deck lacks, combos one card away (none below bracket 3, no two-card combos below bracket 4) and cards to cut
        - Suggested cards come from the commander's EDHREC page, legal and within the color identity,
          without more Game Changers, or more permanent fast mana among them, than the bracket allows.
          Below bracket 4, cards that would complete a two-card combo are left out
        - Requests: the deck site, Scryfall's card collection, one EDHREC page, two Commander Spellbook requests and
          the tag data, which is kept for a day. If EDHREC or Commander Spellbook fail, the analysis goes on without them
    - Formats without a commander, such as `pauper` or `modern` (the formats `validate_deck` checks by the
      60-card rules):
        - The same mana figures for the real deck size, on the play: a 60-card deck sees 10 cards by turn 4,
          not 11, as the first player skips the first draw. The sideboard is left out of the odds
        - Card role counts from the same tags, without targets: there are no common targets for 60-card decks
        - The price of the main deck and of the sideboard
        - Tips on the mana base only: too few lands, colors with too few sources, and more than four lands that
          always enter tapped. A deck over its budget gets the tip on that as well.
          "Too few lands" means that, by the lands alone, the nonland cards can be cast on curve in less
          than 65% of games on average; the tip says how many more lands reach it.
          These thresholds are this server's rough guidance, not a published standard
        - No brackets, Game Changers, EDHREC suggestions or Commander Spellbook requests; the output points to
          `search_combos` with `format` for combos
        - Requests: the deck site, Scryfall's card collection and the tag data
    - `paupercommander`:
        - The Commander stats and tips, without what the format lacks: no brackets, and no EDHREC data,
          which only covers regular Commander. So no cards are named to add or to cut
        - Land range and role targets are this server's rough guidance: 36-39 lands, 10 ramp, 10 card draw and
          8 spot removal; the other roles are only counted.
          A tip on a role gives the `search_cards` query that finds legal cards for it
        - Combos one card away are listed only if Commander Spellbook knows them as legal in Pauper Commander:
          every card common, except for the deck's own commander
        - Tapped lands get no tip, only their cost in the odds: most common lands of several colors enter tapped
        - The deck's legality is not checked; `validate_deck` does that
    - The other Commander-like formats are rejected as `format`, since the Commander advice does not fit them;
      a linked deck in one of them is analyzed as a Commander deck, as before, and the output says so

### Partial card names

`get_card_details`, `check_commander_legality`, `get_card_rulings`, `get_card_price`, `get_card_image`,
`get_edhrec_recommendations` and the commanders of `validate_deck` accept a part of a card name, such as `Atraxa`.

- If one card fits, it is used, and the output names it
- If several fit, the answer lists up to ten of them, most played first, and asks the client to let the user choose
- The list marks possible commanders and also names those beyond the first ten
- If the name is that of a token or another extra, such as `Jace`, `get_card_details` adds the cards it may stand for
- Full names cost no additional request

### Deck links

`validate_deck`, `find_deck_combos`, `estimate_bracket` and `analyze_deck` take either `commander` and `decklist`,
or `deck_url`:
a link to a public deck on moxfield.com or archidekt.com.
`suggest_cards_by_tag` takes the same arguments, but needs no decklist.
Bare deck IDs are not accepted, because they do not say which site is meant.

- The output names the deck that was checked, with its site and link
- The commanders and the main deck are read from the site. `deck_url` together with `decklist` is an error
- If the deck has no commander marked, pass `commander` (and `partner`); one copy of each is taken out of the main deck.
  If it has, they can be omitted, and naming a different commander is an error
- Maybeboard, tokens, attractions and stickers are left out.
  The sideboard is only read by `validate_deck` and `analyze_deck` for formats without a commander
- On Archidekt, a card's first category decides: it is in the sideboard if that is the sideboard, and left out if that
  is a category not included in the deck
- A companion, or an Oathbreaker signature spell on Moxfield, is named in the output but not checked
- `validate_deck` checks a deck by its format on the site, unless `format` is given; see [Other formats](#other-formats)
- `find_deck_combos` and `estimate_bracket` are for Commander decks only, and brackets exist only in Commander.
  They refuse a deck of a format without a commander, and check decks in other Commander-like formats by the
  Commander rules, saying so in the output

### Other formats

For formats without a commander, `validate_deck` checks the rules for constructed decks
(Comprehensive Rules 100.2a and 100.4a, Magic Tournament Rules 6.1 and 6.2 of February 27, 2026):

- At least 60 cards in the main deck, and at most 15 in the sideboard
- At most four copies of a card in the main deck and sideboard together.
  Basic lands are exempt; cards like Relentless Rats or Seven Dwarves set their own limit
- At most one copy of a restricted card, such as in Vintage
- Every card legal in the format by Scryfall's legality data; for Pauper, a card printed at common in paper or on MTGO
- No commander and no color identity: `commander` and `partner` are rejected
- A pasted deck gives its sideboard in `sideboard`, in the same form as `decklist`.
  A "Sideboard" heading inside `decklist` is rejected, so no card is counted in the wrong part
- A linked deck brings its sideboard; a companion counts as a sideboard card

Not checked: rules of a single event, such as a different sideboard size, and the companion's own deck condition.
Commander-like formats other than Commander and Pauper Commander (`duel`, `brawl`, `oathbreaker` and others) and
`gladiator` have their own deck rules and are rejected.
A linked deck in one of them is checked by the Commander rules, as before, and the output says so.

### Pauper Commander

With `format` `paupercommander`, or for a linked Pauper Commander deck, `validate_deck` checks the rules of
[PDH Home Base](https://pdhhomebase.com/rules/), which the format's community maintains:

- 100 cards including the commander, or both commanders, singleton and within the commander's color identity,
  as in Commander
- The commander is a creature that is not a land, a Vehicle, or a Spacecraft with power/toughness; it need not be
  legendary. It must have been printed at uncommon in paper or on Magic Online; printings on MTG Arena do not count
- Two commanders need a partner ability, as in Commander; a Background must be printed at uncommon as well
- Every other card is legal in Pauper Commander by Scryfall's data, which means printed at common and not banned.
  Scryfall's status covers only these 99 cards and calls most uncommon creatures not legal, so the commander is
  checked with one extra Scryfall search for its uncommon printings

The rarity comes from the printings Scryfall lists, so a printing it does not know is not seen.

## Resources (Data Sources)

1. **commander://rules** – Complete Commander format rules
    - Deck construction guidelines
    - Gameplay rules
    - Winning conditions
    - Official sources

2. **commander://banned-list** - JSON-formatted banned list
    - Real-time data
    - Card names, types, and mana costs
    - Total count of banned cards

3. **rules://comprehensive** - Full official Magic: The Gathering Comprehensive Rules (fetched from WotC, large)
   - Fetched at runtime from the official WotC page
   - Cached for repeated use
   - Includes all rules sections and glossary

4. **ui://mtg-card** - Card image widget for MCP Apps hosts
   - Linked from the `get_card_image` tool, so supporting hosts render the card inline
   - Loads the image from `cards.scryfall.io`, the only host the widget may contact
   - Hosts without MCP Apps support get the image link as text

5. **ui://mtg-cards** - Card list view for MCP Apps hosts
   - Linked from the `show_cards` tool
   - Contains no external scripts and loads only images, from `cards.scryfall.io`; the mana symbols are built in
   - Loads the printings of a card with `get_card_printings`, if the host lets views call tools
   - Shows prices from the marketplace of the call or of the `--price-market` setting, or else by the region
   - Takes the region from the time zone of the host or the browser, or from the language if there is none
   - The time zone and the language stay in the view; no location service is used

## Prompts (Guided Workflows)

1. **build_commander_deck** – Step-by-step workflow for building a legal 100-card Commander deck
    - Arguments: `commander` (required), `partner` for a second commander, `bracket` (1–5),
      `budget` for the whole deck (e.g. `150` or `150 EUR`; USD, EUR or BRL) and `theme`
    - Uses this server's own tools: card details, EDHREC recommendations, card search, `validate_deck`
      until the deck passes, then `find_deck_combos` and `estimate_bracket`, and `show_cards` for the finished deck
    - With a budget in USD or EUR, `analyze_deck` checks the price of the deck
    - Without `bracket`, the client is told to ask for it; `budget` and `theme` are only mentioned as optional
    - Covers color identity, the singleton rule, card count, rough land/ramp/draw/removal targets and the
      official Commander bracket guidance
    - Asks for one `N Card Name` per line as the result, the format Moxfield and Archidekt import
    - Clients list it in their prompt menu or as a slash command

2. **build_constructed_deck** – Step-by-step workflow for building a legal 60-card deck without a commander
    - Arguments: `format` (required; e.g. `pauper`, `modern`, `legacy`, `vintage`, `pioneer`, `standard`),
      `idea` (a card, a strategy such as `mono-blue tempo`, or colors), `budget` as above,
      and `sideboard` (`yes` by default, or `no`)
    - Rejects Commander formats and Gladiator, a 100-card singleton format, with the list of accepted formats
    - Covers deck size, the four-copy limit, a 15-card sideboard, restricted cards where the format has them,
      Pauper's commons-only rule and rough land counts by curve
    - Uses the banned list, legality checks and `search_cards` with `f:<format>`, Archidekt decks with the same
      key card, and `search_combos` for combo decks
    - With a budget in USD or EUR, `analyze_deck` checks the price of the deck; for BRL, `get_card_price` is used
    - Asks for `validate_deck` with `format` where the tool supports it; where it does not, the client counts
      the cards itself and checks their legality with one `search_cards` query of exact names
    - Then asks for `analyze_deck` with `format`, if the tool takes it, and for the mana base tips that fit the plan
    - Shows the main deck and the sideboard with two `show_cards` calls, and asks for each as its own import list
    - The server has no metagame or tournament data, so the prompt tells the client not to claim any

## Building a Deck in a Conversation

The prompt is optional: "Build me a Commander deck with Atraxa" works too.
The server's instructions, tool descriptions and results tell the client to:

- read the current text of every card before it suggests a card, combo or play, and check each step against
  the exact words and the rules; results that only name cards repeat this
- count mana net of what an ability costs: a filter that takes {1} for one mana of any color adds none
- show the cards of an answer that lists several with `show_cards`, except for drafts of a deck
- show the cards with `show_cards` if a name fits several, and then ask which one is meant
- ask for the target bracket if none was named, with a short explanation of the five official ones
- show the finished deck once with `show_cards`, after it passed `validate_deck`

This is guidance, not a guarantee.
Some clients do not pass the instructions on, and a model may ask from memory before it calls a tool.
For that case, `get_edhrec_recommendations` also returns the current brackets when called without a filter.
The prompt is the more reliable way, because its steps are part of the request itself.

## Example queries

Once connected to Claude Desktop, you can ask questions like:

**Card Data:**

- "Search for blue counterspells in Commander"
- "Is Mana Crypt legal in Commander?"
- "What are the official rulings for Doubling Season?"
- "How much does Sol Ring cost in BRL?"
- "Show me the current Commander banned list"
- "Is Sol Ring legal in Vintage?"
- "What is banned in Pauper?"
- "Which Game Changers can I play in an Azorius deck?"
- "Show me pictures of Thassa's Oracle, Demonic Consultation and Delver of Secrets"
- "Validate my Commander deck with Atraxa as commander"
- "Validate my deck with Tymna the Weaver and Kraum, Ludevic's Opus as commanders"
- "Is this deck legal, and which bracket is it? <https://moxfield.com/decks/abc123>"

**Moxfield:**

- "Fetch this Moxfield deck: <https://www.moxfield.com/decks/abc123>"
- "Show me decks by user JohnDoe on Moxfield"
- "What's in the mainboard of Moxfield deck xyz789?"
- "Search Moxfield for top Atraxa, Praetors' Voice decks"
- "Find the most popular Thrasios decks on Moxfield sorted by views"
- "Find Pauper decks with Lightning Bolt on Moxfield"

**Archidekt:**

- "Fetch this Archidekt deck: <https://archidekt.com/decks/12345>"
- "Show me decks by user NorwegianWhaler on Archidekt"
- "What's the commander and decklist for Archidekt deck 67890?"
- "Find popular Pauper decks with Tolarian Terror on Archidekt"

**EDHREC:**

- "What are the best cards for Atraxa, Praetors' Voice, according to EDHREC?"
- "Show me popular combos in Dimir colors (ub)"
- "What are high-synergy cards for Meren of Clan Nel Toth?"
- "Get me the top 5-color combos for WUBRG"
- "What are the saltiest cards in Commander?"
- "Show me the most played Azorius cards on EDHREC"
- "Which commanders are most played this month on EDHREC?"

**Commander Spellbook:**

- "Which combos use Thassa's Oracle in Dimir?"
- "Which Pauper combos use Ivy Lane Denizen?"
- "Find infinite combos that are legal in Pauper"
- "Which combos are in my deck, and which am I one card short of?"
- "Which Commander bracket is my deck, and why?"

**Cards for a theme:**

- "Suggest counter doublers that my deck does not have yet: <https://moxfield.com/decks/abc123>"
- "Which community tags fit a sacrifice theme?"
