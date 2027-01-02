"""Export the same non-secret editing instructions for both native clients."""
from pathlib import Path
import json
import re

root = Path(__file__).resolve().parents[1]
source = (root / 'internal/server/edit.go').read_text(encoding='utf-8')
agent = (root / 'internal/server/agent.go').read_text(encoding='utf-8')
values = {'reviewPrompt': agent.split('const reviewPrompt = `')[1].split('`')[0]}
item = {"type": "object", "properties": {"position": {"type": "integer"}, "word": {"type": "string"}},
        "required": ["position", "word"], "additionalProperties": False}
schema = {"type": "object", "properties": {"items": {"type": "array", "items": item}},
          "required": ["items"], "additionalProperties": False}
values["agentInit"] = json.dumps({"id": 1, "method": "initialize", "params": {
    "clientInfo": {"name": "sayit", "version": "0.1.4"}, "capabilities": {"experimentalApi": True}}})
values["agentThread"] = json.dumps({"id": 2, "method": "thread/start", "params": {
    "ephemeral": True, "isolatedDynamicTools": True, "environments": [],
    "baseInstructions": values.pop("reviewPrompt"), "developerInstructions": "Use the provided tool only.",
    "dynamicTools": [{"type": "function", "name": "submit_spellings",
                      "description": "Submit all spelling corrections", "inputSchema": schema}]}})
for name in ['stylePrompt','plainPrompt','basePrompt','dictate','correctionPrompt','recalculationPrompt',
             'segmentPrompt','edit','dictationReminder','revisionReminder','selectionReminder']:
    value = re.search(r'^const '+name+r' = (`[^`]*`|"[^\n]*")',source,re.M)[1]
    values[name] = value[1:-1] if value.startswith('`') else json.loads(value)
for name in ['spokenNumber','correctionCue']:
    values[name] = re.search('var '+name+r' = regexp.MustCompile\(`([^`]*)`',source)[1]
presets = (root / 'internal/protocol/types.go').read_text(encoding='utf-8').split('var Presets = map[string]string',1)[1]
values.update(json.JSONDecoder().raw_decode(presets)[0])
dest = root / 'build/editor.json'
dest.parent.mkdir(exist_ok=True)
dest.write_text(json.dumps(values,ensure_ascii=False),encoding='utf-8')
