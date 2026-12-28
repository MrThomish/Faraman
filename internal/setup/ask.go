package setup

import (
	"errors"
	"fmt"
	"io"
	"net"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Questions are plain lines, one after the other: they work over any
// connection and with a screen reader.

func (s *Setup) say(format string, args ...any) { fmt.Fprintf(s.Out, format+"\n", args...) }

func (s *Setup) title(text string) { s.say("\n== %s ==", text) }

// ask repeats a question until the answer passes the check. An empty answer
// takes the proposed one.
func (s *Setup) ask(question, proposed string, check func(string) error) (string, error) {
	for {
		if proposed == "" {
			fmt.Fprintf(s.Out, "%s: ", question)
		} else {
			fmt.Fprintf(s.Out, "%s [%s]: ", question, proposed)
		}
		answer, err := s.In.ReadString('\n')
		answer = strings.TrimSpace(answer)
		if err != nil && (!errors.Is(err, io.EOF) || answer == "") {
			return "", fmt.Errorf("the questions stopped before the end: %w", err)
		}
		if answer == "" {
			answer = proposed
		}
		if err := check(answer); err != nil {
			s.say("  This answer does not fit: %v.", err)
			continue
		}
		return answer, nil
	}
}

func anything(string) error { return nil }

func needed(answer string) error {
	if answer == "" {
		return errors.New("something is expected here")
	}
	return nil
}

func (s *Setup) yes(question string, proposed bool) (bool, error) {
	hint := "y/N"
	if proposed {
		hint = "Y/n"
	}
	answer, err := s.ask(question+" ("+hint+")", "", func(a string) error {
		if !slices.Contains([]string{"", "y", "yes", "n", "no"}, strings.ToLower(a)) {
			return errors.New("answer y or n")
		}
		return nil
	})
	if answer == "" {
		return proposed, err
	}
	return strings.HasPrefix(strings.ToLower(answer), "y"), err
}

// choose returns the positions of the chosen lines, in their order.
func (s *Setup) choose(options []string, proposed string, several bool) ([]int, error) {
	for i, o := range options {
		s.say("  %d. %s", i+1, o)
	}
	question := "Number"
	if several {
		question = "Number, or several separated by commas"
	}
	var chosen []int
	_, err := s.ask(question, proposed, func(a string) error {
		chosen = nil
		for _, part := range split(a) {
			n, err := strconv.Atoi(part)
			if err != nil || n < 1 || n > len(options) {
				return fmt.Errorf("type a number from 1 to %d", len(options))
			}
			if !slices.Contains(chosen, n-1) {
				chosen = append(chosen, n-1)
			}
		}
		if len(chosen) == 0 {
			return fmt.Errorf("type a number from 1 to %d", len(options))
		}
		if len(chosen) > 1 && !several {
			return errors.New("type a single number")
		}
		return nil
	})
	slices.Sort(chosen)
	return chosen, err
}

func split(list string) []string {
	return strings.FieldsFunc(list, func(r rune) bool { return r == ',' || r == ' ' })
}

var hostName = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?)*$`)

// isHost accepts a name or an IP address, without a port.
func isHost(a string) error {
	if net.ParseIP(a) == nil && (len(a) > 253 || !hostName.MatchString(a) || onlyDigits(a)) {
		return fmt.Errorf("%q is neither a name nor an IP address; leave out https:// and the port", a)
	}
	return nil
}

// onlyDigits finds a mistyped IPv4 address, which looks like a name.
func onlyDigits(a string) bool { return strings.Trim(a, "0123456789.") == "" }

func areHosts(a string) error {
	if len(split(a)) == 0 {
		return needed("")
	}
	for _, h := range split(a) {
		if err := isHost(h); err != nil {
			return err
		}
	}
	return nil
}
