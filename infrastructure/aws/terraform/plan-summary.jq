# Never forward Terraform diagnostics, addresses, state, values or free text.
def count_ok: type == "number" and . >= 0 and . == floor;
[$sha | select(test("^[a-f0-9]{40}$"))] as $commit |
[inputs | select(.type == "change_summary") | .changes] |
select(length == 1 and ($commit | length == 1)) | .[0] |
select(.operation == "plan" and (.add | count_ok) and
       (.change | count_ok) and (.remove | count_ok)) |
{sha: $sha, add: .add, change: .change, remove: .remove}
