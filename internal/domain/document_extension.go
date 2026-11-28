package domain

// WrapRepository replaces the service's repository with wrap(repository):
// an add-on's extension of the document is read and written with its
// header this way, in the transaction of every write of the service.
func (s *BaseHeaderDocumentService[T]) WrapRepository(wrap func(HeaderDocumentRepository[T]) HeaderDocumentRepository[T]) {
	s.Repo = wrap(s.Repo)
}
