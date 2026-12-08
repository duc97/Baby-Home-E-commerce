package outbox

// FailAfterPublish makes the relay fail between a publish and the mark, as a crash there would.
func (r *Relay) FailAfterPublish(f func(id string) error) { r.afterPublish = f }
