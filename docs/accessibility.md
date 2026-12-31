# Accessibility

Target: [WCAG 2.2](https://www.w3.org/TR/WCAG22/) level AA, and the French RGAA 4.1.2. **No audit has been made. No conformance is claimed.**

## Checked automatically

At each change, with [axe-core](https://github.com/dequelabs/axe-core) and tests of our own (`e2e/`), in Chromium, on the pages in French, whose texts are the longer ones. On every type of page:

- in both themes, contrasts, labels, headings, landmarks, languages, table headers;
- no sideways scrolling of the page at 320 px, also with very large text (wide tables scroll inside their own area);
- targets of at least 24 by 24 px.

On the main pages: use with the keyboard alone, with a visible focus, errors and failures written in words, and the forced colours of a device.

The pages in English pass axe-core too, in the light theme. A few pages are not opened by these tests, for example those that follow an access link.

The other sets of colours only change colours: on every page and in both themes, axe-core checks their contrasts. High contrast must reach 7:1 for every text (criterion 1.4.6).

`TestColours` in `internal/web/colours_test.go` reads the style sheet and refuses a set of colours when:

- a text has less than 4.5:1, or a useful outline or icon less than 3:1 (criteria 1.4.3 and 1.4.11);
- two statuses, or a status and a link, are too close for a person with protanopia, deuteranopia or tritanopia. These are calculated with the [model of Machado, Oliveira and Fernandes](https://www.inf.ufrgs.br/~oliveira/pubs_files/CVD_Simulation/CVD_Simulation.html). The least distance is 2.5 times the smallest one that can be noticed, 0.02 in Oklab according to [CSS Color 4](https://www.w3.org/TR/css-color-4/). The factor 2.5 is our choice, not a standard.

## Choices

- A status always has an icon with its own shape and a text. Colour only repeats it.
- The menu folds each service with the standard `details` element of HTML, which browsers and screen readers already know. The service of the current page is always unfolded.
- The blocks of the overview can be dragged, but never have to be (criterion 2.5.7): the same handle opens a menu that moves or removes the block, with a click or the keyboard, and without JavaScript. The focus stays on the button that was pressed, so that a block can be moved several times in a row. A message says what was done and where the block is now, and a removal can be undone. The order on the screen is the order of the page.
- Pages do not refresh by themselves. A message offers to do it.
- The session length is chosen at sign-in, up to 24 hours (criterion 2.2.1).
- The trial of a certificate ends after 10 minutes, which cannot be made longer: this limit is what lets people in again when browsers refuse the certificate. The page gives the time of its end, one button is enough to keep the certificate, and the trial can be started again.
- The QR code of a second factor always comes with its key in letters, in groups of four.
- A form that is refused keeps what was typed, except passwords and codes, and says why at its top. The title of the page then starts with "Error". The QR code stays the same, so that it is not scanned twice.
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
- [ ] Review it against the RGAA grid, and against RGAA 5 once published.
