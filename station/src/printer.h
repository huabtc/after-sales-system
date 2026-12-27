#pragma once

#include "label.h"

// Sends a label to the printer. Blocks, so call it off the main thread.
// Returns an empty string, or what went wrong.
QString printLabel(const Label &label, const PrinterConfig &printer);
