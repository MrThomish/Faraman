# Accessibility

Target: [WCAG 2.2](https://www.w3.org/TR/WCAG22/) level AA, and the French RGAA 4.1.2. **No independent audit has been made, and no screen reader was used yet. No conformance is claimed.**

If something stops you, or gets in your way, [say it](https://github.com/MrThomish/Faraman/issues/new?template=problem.yml), with the browser and the assistive technology that you use, and without any real name or address.

## Reviewed with the RGAA grid

On 31 December 2026, those who write Faraman went through every page with the [106 criteria of RGAA 4.1.2](https://accessibilite.numerique.gouv.fr/methode/criteres-et-tests/): each page of the demonstration, its forms refused on purpose, the menus open, and the failures of a source. They read the HTML, what the browser gives to assistive technologies, and the code that writes both. The [changelog](../CHANGELOG.md) says what was corrected.

What this review is not:

- **Not an audit.** It was made by the authors of the pages. A statement of accessibility is the [result of an actual evaluation](https://accessibilite.numerique.gouv.fr/obligations/declaration-accessibilite/): an organisation that must publish one has its own installation evaluated, with its own names and data.
- **Not a test with assistive technologies.** The RGAA asks for some criteria to be tried [with a screen reader](https://accessibilite.numerique.gouv.fr/methode/environnement-de-test/), such as NVDA with Firefox or VoiceOver with Safari. What depends on it stays open: the menus that unfold, the handle of the blocks, and the messages that appear.

The [beta of RGAA 5](https://rgaa5.accessibilite.numerique.gouv.fr/notes/), which does not apply yet, was read too. The new criteria that concern these pages, such as the size of targets, the focus that is never covered, an alternative to dragging, and help at the same place on each page, showed nothing more to correct.

## Checked automatically

At each change, with [axe-core](https://github.com/dequelabs/axe-core) and tests of our own (`e2e/`), in Chromium, on the pages in French, whose texts are the longer ones. On every type of page:

- in both themes, contrasts, labels, headings, landmarks, languages, table headers;
- no sideways scrolling of the page at 320 px, also with very large text (wide tables scroll inside their own area);
- targets of at least 24 by 24 px;
- nothing cut, covered or lost with the spacing of criterion 1.4.12, nor with text at 200 %, on a wide screen;
- "required" written in the label of each field that must be filled, lists that Safari still calls lists, and no tag used only for its look.

On the main pages: use with the keyboard alone, with a visible focus, errors and failures written in words, a refused form that points at the field, and the forced colours of a device.

`internal/web/accessible_test.go` refuses the forms for most of their possible reasons, and checks which field each one points at. It also checks that windows have different titles, and that a text that an agent gives in another language says so.

The pages in English pass axe-core too, in the light theme. A few pages are not opened by these tests, for example those that follow an access link.

The other sets of colours only change colours: on every page and in both themes, axe-core checks their contrasts. High contrast must reach 7:1 for every text (criterion 1.4.6).

`TestColours` in `internal/web/colours_test.go` reads the style sheet and refuses a set of colours when:

- a text has less than 4.5:1, or a useful outline or icon less than 3:1 (criteria 1.4.3 and 1.4.11);
- two statuses, or a status and a link, are too close for a person with protanopia, deuteranopia or tritanopia. These are calculated with the [model of Machado, Oliveira and Fernandes](https://www.inf.ufrgs.br/~oliveira/pubs_files/CVD_Simulation/CVD_Simulation.html). The least distance is 2.5 times the smallest one that can be noticed, 0.02 in Oklab according to [CSS Color 4](https://www.w3.org/TR/css-color-4/). The factor 2.5 is our choice, not a standard.

## Choices

- A status always has an icon with its own shape and a text. Colour only repeats it.
- The menu folds each service with the standard `details` element of HTML, which browsers and screen readers already know. The service of the current page is always unfolded.
- The machines are one link of the menu, which stays marked as current on the page of each machine. In their list, the name of a machine is a link and the header of its row.
- The page of a device is opened in the same way, from the first cell of a row. What is not certain there is under a title that says so, and its dashed outline only repeats it.
- The blocks of the overview can be dragged, but never have to be (criterion 2.5.7): the same handle opens a menu that moves or removes the block, with a click or the keyboard, and without JavaScript. The focus stays on the button that was pressed, so that a block can be moved several times in a row. A message says what was done and where the block is now, and a removal can be undone. The order on the screen is the order of the page.
- Pages do not refresh by themselves. A message offers to do it.
- The session length is chosen at sign-in, up to 24 hours (criterion 2.2.1).
- The trial of a certificate ends after 10 minutes, which cannot be made longer: this limit is what lets people in again when browsers refuse the certificate. The page gives the time of its end, one button is enough to keep the certificate, and the trial can be started again.
- The QR code of a second factor always comes with its key in letters, in groups of four.
- A form that is refused keeps what was typed, except passwords and codes, and says why at its top. The title of the page then starts with "Error". The wrong field has a thicker border, and gives the reason to a screen reader. When the password or the code that confirms a change is wrong, both fields give the reason and neither is marked: the page never tells which one it was. The QR code stays the same, so that it is not scanned twice.
- Fields that must be filled say "required", and the e-mail address of an account says "optional". Instructions name what they speak of, and never say only where it is on the screen.
- The title of a window names the account, the search or the page of a long table that it shows, so that tabs can be told apart.
- Removing or blocking an account has a page of its own, which says what will happen before it does (criterion 3.3.4).
- Sign-in allows pasting and password managers, and asks for no puzzle (criterion 3.3.8).
- The assistant in the terminal, `faraman setup`, asks one question per line, with numbers to choose from. Nothing is drawn or erased on the screen, and `-qr=false` leaves out the QR code.
- Colours, theme, text size and row spacing can be chosen. There is no separate mode for people who are colour-blind: every set of colours must suit them, since many [do not know that they are](https://www.nei.nih.gov/eye-health-information/eye-conditions-and-diseases/color-blindness), and since the sign-in page comes before any choice.
- A device that asks for more contrast gets the set High contrast, whatever was chosen. The forced colours of the device are followed, and nothing moves.

## Still to be done by people

- [ ] Read the main pages with NVDA and Firefox, then VoiceOver and Safari.
- [ ] Go through `faraman setup` with a screen reader.
- [ ] Use the interface with the browser zoomed to 200 % and 400 %.
- [ ] Use it in Windows contrast themes.
- [ ] Have the sets of colours read by people who are colour-blind or have low vision. Only calculations were made.
- [ ] Have it tried by people with disabilities.
- [ ] Have it audited by someone who did not write it.
- [ ] Review it again with RGAA 5 once it applies.
