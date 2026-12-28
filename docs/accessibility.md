# Accessibility

Target: [WCAG 2.2](https://www.w3.org/TR/WCAG22/) level AA, and the French RGAA 4.1.2. **No audit has been made. No conformance is claimed.**

## Checked automatically

At each change, on every page, in both themes, with [axe-core](https://github.com/dequelabs/axe-core) and tests of our own (`e2e/`):

- contrasts, labels, headings, landmarks, languages, table headers;
- use with the keyboard alone, with a visible focus;
- no sideways scrolling of the page at 320 px, also with very large text (wide tables scroll inside their own area);
- targets of at least 24 by 24 px;
- errors and failures written in words.

## Choices

- A status always has an icon with its own shape and a text. Colour only repeats it.
- The menu folds each service with the standard `details` element of HTML, which browsers and screen readers already know. The service of the current page is always unfolded.
- The blocks of the overview are ordered with buttons, without dragging (criterion 2.5.7). The focus stays on the button that was pressed, so that a block can be moved several times in a row. The order on the screen is the order of the page.
- Pages do not refresh by themselves. A message offers to do it.
- The session length is chosen at sign-in, up to 24 hours (criterion 2.2.1).
- Sign-in allows pasting and password managers, and asks for no puzzle (criterion 3.3.8).
- Theme, text size and row spacing can be chosen. The contrast and forced colours settings of the device are followed, and nothing moves.

## Still to be done by people

- [ ] Read the main pages with NVDA and Firefox, then VoiceOver and Safari.
- [ ] Use the interface with the browser zoomed to 200 % and 400 %.
- [ ] Use it in Windows contrast themes.
- [ ] Have it tried by people with disabilities.
- [ ] Review it against the RGAA grid, and against RGAA 5 once published.
