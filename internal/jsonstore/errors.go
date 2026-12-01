package jsonstore

import "errors"

var (
	errNestedTx  = errors.New("jsonstore: nested transactions are not supported")
	errTxClosed  = errors.New("jsonstore: transaction has already been committed or rolled back")
	errNoRows    = errors.New("jsonstore: no rows in result set")
	errSyntax    = errors.New("jsonstore: unsupported or malformed SQL")
	errNoTable   = errors.New("jsonstore: unknown table")
	errNoColumn  = errors.New("jsonstore: unknown column")
	errArgCount  = errors.New("jsonstore: wrong number of arguments")
	errValueType = errors.New("jsonstore: unsupported value type")
)
