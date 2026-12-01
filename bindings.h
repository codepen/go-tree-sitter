#ifndef TREE_SITTER_BINDINGS_H_
#define TREE_SITTER_BINDINGS_H_

#include "api.h"

TSLogger stderr_logger_new(bool include_lexing);

typedef struct
{
    int read_function_id;
    char *previous_content;
} ParsePayload;

extern char *callReadFunc(int id, uint32_t byteIndex, TSPoint position, uint32_t *bytesRead);
// cancel points at a flag that stops the parse once it is non-zero; timeout_micros == 0 means no limit.
TSTree *call_ts_parser_parse(TSParser *self, const TSTree *old_tree, int read_function_id, TSInputEncoding encoding, const size_t *cancel, uint64_t timeout_micros);
TSTree *call_ts_parser_parse_string(TSParser *self, const TSTree *old_tree, const char *string, uint32_t length, const size_t *cancel, uint64_t timeout_micros);

#endif
