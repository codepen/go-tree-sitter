#include "api.h"
#include "bindings.h"
#include <string.h>
#include <stdio.h>
#include <stdlib.h>
#include <time.h>

static void stderr_log(void *payload, TSLogType type, const char *msg)
{
    bool include_lexing = (bool)payload;
    switch (type)
    {
    case TSLogTypeParse:
        fprintf(stderr, "* %s\n", msg);
        break;
    case TSLogTypeLex:
        if (include_lexing)
            fprintf(stderr, "  %s\n", msg);
        break;
    }
}

TSLogger stderr_logger_new(bool include_lexing)
{
    TSLogger result;
    result.payload = (void *)include_lexing;
    result.log = stderr_log;
    return result;
}

const char *call_callReadFunc(void *payload, uint32_t byte_index, TSPoint position, uint32_t *bytes_read)
{
    ParsePayload *p = payload;
    if (p->previous_content != NULL)
    {
        free(p->previous_content);
    }
    p->previous_content = callReadFunc(p->read_function_id, byte_index, position, bytes_read);
    return p->previous_content;
}

// tree-sitter 0.26 removed ts_parser_set_cancellation_flag and ts_parser_set_timeout_micros;
// both are now implemented through the progress callback of ts_parser_parse_with_options.
typedef struct
{
    const size_t *cancel;
    uint64_t deadline_ns; // monotonic clock, 0 = no deadline
} ParseLimits;

static uint64_t now_ns(void)
{
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (uint64_t)ts.tv_sec * 1000000000u + (uint64_t)ts.tv_nsec;
}

static bool parse_should_stop(TSParseState *state)
{
    ParseLimits *limits = state->payload;
    return __atomic_load_n(limits->cancel, __ATOMIC_RELAXED) ||
           (limits->deadline_ns && now_ns() > limits->deadline_ns);
}

static TSTree *parse_with_limits(TSParser *self, const TSTree *old_tree, TSInput input, const size_t *cancel, uint64_t timeout_micros)
{
    ParseLimits limits = {cancel, timeout_micros ? now_ns() + timeout_micros * 1000 : 0};
    TSParseOptions options = {&limits, parse_should_stop};
    return ts_parser_parse_with_options(self, old_tree, input, options);
}

TSTree *call_ts_parser_parse(TSParser *self, const TSTree *old_tree, int read_function_id, TSInputEncoding encoding, const size_t *cancel, uint64_t timeout_micros)
{
    ParsePayload payload = {read_function_id, NULL};
    TSInput input = {&payload, call_callReadFunc, encoding, NULL};
    TSTree *tree = parse_with_limits(self, old_tree, input, cancel, timeout_micros);
    if (payload.previous_content != NULL)
    {
        free(payload.previous_content);
    }
    return tree;
}

typedef struct
{
    const char *string;
    uint32_t length;
} StringInput;

static const char *string_read(void *payload, uint32_t byte_index, TSPoint position, uint32_t *bytes_read)
{
    StringInput *input = payload;
    if (byte_index >= input->length)
    {
        *bytes_read = 0;
        return "";
    }
    *bytes_read = input->length - byte_index;
    return input->string + byte_index;
}

TSTree *call_ts_parser_parse_string(TSParser *self, const TSTree *old_tree, const char *string, uint32_t length, const size_t *cancel, uint64_t timeout_micros)
{
    StringInput string_input = {string, length};
    TSInput input = {&string_input, string_read, TSInputEncodingUTF8, NULL};
    return parse_with_limits(self, old_tree, input, cancel, timeout_micros);
}
