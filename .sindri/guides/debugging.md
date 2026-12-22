# Debugging guide

1. **Reproduce.** Get the exact command, input and message. If it is intermittent, find what varies:
   order, time, concurrency or data.
2. **Read the whole error**, starting with the first failure, not the last.
3. **Reduce.** Find the smallest case that fails, and the last change or layer where the data was right.
4. **Write one hypothesis** and an observation that could disprove it. Test one thing at a time.
5. **Fix the cause**, not the symptom. Search for the same mistake in other places.
6. **Prove it.** The test that failed now passes, and so does the rest of the suite.
7. **Clean up** temporary logs and changes that did not help.

After three failed attempts, stop. Write down what you know, what you ruled out and what information
is missing, and ask.

Do not hide a failure with an empty catch, a longer wait, a retry or a skipped test. Do not delete
data, reset the repository or change shared environments to test a hypothesis.
