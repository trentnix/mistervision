package browser

import "mistervision/internal/connection"

// requireSignIn preserves an active account decision when background work loses
// authorization. The failure becomes visible if removal leaves the account open.
func (s *browserSession) requireSignIn(err error) {
	if s.connection.forgetting {
		s.pendingAuthError = err
		return
	}
	s.resetAccountWork()
	s.model.EndMusicQueue()
	if s.controller.running {
		s.controller.stopByUser()
	}
	s.setup = s.setupPresentation(err)
}

// setupHasFocus keeps rendering and input on the same screen, including
// while an expired session's decoder stops. About can cover setup except
// when an account confirmation needs an answer.
func (s *browserSession) setupHasFocus() bool {
	return s.setup.Kind == connection.SetupConfirm || (!s.about.Visible && s.setup.Kind != connection.SetupHidden)
}

// setupPresentation requests safe progress or recovery instructions. A missing
// connector is an assembly error, not a choice of default provider.
func (s *browserSession) setupPresentation(err error) connection.Presentation {
	if s.config.Connector != nil {
		p := s.config.Connector.Describe(err)
		p.Back = s.setup.Back
		return p
	}
	if err == nil {
		return connection.Presentation{Kind: connection.SetupConnecting, Title: "Connecting"}
	}
	return connection.Presentation{Kind: connection.SetupFailure, Title: titleServerUnavailable, Message: messageNoConnection, Retry: "Retry"}
}
