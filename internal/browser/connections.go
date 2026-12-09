package browser

import (
	"mistervision/internal/connection"
	"mistervision/internal/input/control"
	"mistervision/internal/rendering"
)

// canOpenServers is shared by the error hint and its Down action.
func (s *browserSession) canOpenServers() bool {
	return len(s.about.Connections) > 0 && (s.setup.Kind == rendering.SetupFailure ||
		s.setup.Kind == rendering.SetupHidden && s.model.Current().serverUnavailable)
}

// openServers opens the chooser from setup or a failed browsing request.
func (s *browserSession) openServers() bool {
	a := &s.about
	if len(a.Connections) == 0 {
		return false
	}
	s.serversFromBrowse = s.setup.Kind == rendering.SetupHidden
	a.Visible, a.ConnectionsVisible = true, true
	a.ConnectionPath = nil
	a.ConnectionSelected = 0
	a.ConnectionMessage = ""
	return true
}

// handleConnectionKey keeps the active session intact while the user browses
// choices. Only a usable selection requests a new session from the application.
func (s *browserSession) handleConnectionKey(key control.Action) bool {
	a := &s.about
	_, choices := a.ConnectionChoices()
	switch key {
	case control.Back:
		if a.ConnectionMessage != "" {
			a.ConnectionMessage = ""
			return true
		}
		if len(a.ConnectionPath) > 0 {
			last := len(a.ConnectionPath) - 1
			a.ConnectionSelected = a.ConnectionPath[last]
			a.ConnectionPath = a.ConnectionPath[:last]
		} else if s.setup.Kind != rendering.SetupHidden {
			// Setup has no carousel beneath it. Leave the attempt instead of
			// cycling through About and the server picker again.
			if s.config.ReturnConnectionID != "" {
				s.changeConnection(s.config.ReturnConnectionID)
			} else {
				s.connection.cancel()
				s.model.Quit = true
			}
		} else {
			a.ConnectionsVisible = false
			if s.serversFromBrowse {
				a.Visible = false
				s.serversFromBrowse = false
			}
		}
		a.ConnectionMessage = ""
	case control.About:
		s.serversFromBrowse = false
		a.ConnectionsVisible = false
		a.Visible = false
		a.ConnectionPath = nil
		a.ConnectionSelected = 0
	case control.Up:
		a.ConnectionSelected = max(0, a.ConnectionSelected-1)
		a.ConnectionMessage = ""
	case control.Down:
		a.ConnectionSelected = min(max(0, len(choices)-1), a.ConnectionSelected+1)
		a.ConnectionMessage = ""
	case control.Open:
		if a.ConnectionSelected < 0 || a.ConnectionSelected >= len(choices) {
			return false
		}
		choice := choices[a.ConnectionSelected]
		if len(choice.Children) > 0 {
			a.ConnectionPath = append(a.ConnectionPath, a.ConnectionSelected)
			a.ConnectionSelected = 0
		} else if choice.Help != "" {
			a.ConnectionMessage = choice.Help
		} else {
			s.changeConnection(choice.ID)
		}
	}
	return true
}

// refreshConnections borrows the catalog's latest snapshot after authentication.
// The browser owns selection state, never the available connections themselves.
func (s *browserSession) refreshConnections() {
	if s.config.Connections != nil {
		s.about.Connections = s.config.Connections()
	}
}

// changeConnection carries the last working route through unfinished attempts.
// Assembly reuses its retained sign-in and browsing state when setup is canceled.
func (s *browserSession) changeConnection(id string) {
	returnID := s.config.ReturnConnectionID
	if s.client != nil && s.setup.Kind == rendering.SetupHidden {
		if id == s.config.ConnectionID {
			s.serversFromBrowse = false
			s.about.Visible = false
			s.about.ConnectionsVisible = false
			s.about.ConnectionPath = nil
			s.about.ConnectionSelected = 0
			return
		}
		returnID = s.config.ConnectionID
	}
	s.connectionChange = &connection.Change{ID: id, ReturnID: returnID}
	s.model.Quit = true
}
