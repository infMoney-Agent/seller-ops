import assert from 'node:assert/strict';
export { describe, test } from 'node:test';

function matchesSubset(actual, expected) {
  if (Object.is(actual, expected)) return true;
  if (expected === null || typeof expected !== 'object') return false;
  if (actual === null || typeof actual !== 'object') return false;
  if (Array.isArray(expected)) {
    if (!Array.isArray(actual) || actual.length !== expected.length) return false;
    return expected.every((item, idx) => matchesSubset(actual[idx], item));
  }
  for (const [k, v] of Object.entries(expected)) {
    if (!(k in actual) || !matchesSubset(actual[k], v)) return false;
  }
  return true;
}

function makeMatchers(actual, inverted) {
  const check = (pass, message) => {
    if (inverted ? pass : !pass) {
      assert.fail(message);
    }
  };
  return {
    toBe(expected) {
      if (inverted) {
        assert.notStrictEqual(actual, expected);
      } else {
        assert.strictEqual(actual, expected);
      }
    },
    toEqual(expected) {
      if (inverted) {
        assert.notDeepStrictEqual(actual, expected);
      } else {
        assert.deepStrictEqual(actual, expected);
      }
    },
    toBeNull() {
      check(actual === null, `Expected ${String(actual)} ${inverted ? 'not ' : ''}to be null`);
    },
    toBeUndefined() {
      check(
        actual === undefined,
        `Expected ${String(actual)} ${inverted ? 'not ' : ''}to be undefined`
      );
    },
    toBeDefined() {
      check(
        actual !== undefined,
        `Expected ${String(actual)} ${inverted ? 'not ' : ''}to be defined`
      );
    },
    toHaveLength(expected) {
      const len = actual?.length;
      check(
        len === expected,
        `Expected length ${String(len)} ${inverted ? 'not ' : ''}to be ${expected}`
      );
    },
    toContain(expected) {
      const pass =
        typeof actual === 'string'
          ? actual.includes(expected)
          : Array.isArray(actual)
            ? actual.includes(expected)
            : false;
      check(pass, `Expected ${JSON.stringify(actual)} ${inverted ? 'not ' : ''}to contain ${JSON.stringify(expected)}`);
    },
    toMatchObject(expected) {
      check(
        matchesSubset(actual, expected),
        `Expected ${JSON.stringify(actual)} ${inverted ? 'not ' : ''}to match ${JSON.stringify(expected)}`
      );
    },
    toThrow(expected) {
      if (typeof actual !== 'function') {
        assert.fail('Expected value to be a function');
      }
      if (inverted) {
        assert.doesNotThrow(actual);
      } else if (expected !== undefined) {
        assert.throws(actual, expected);
      } else {
        assert.throws(actual);
      }
    }
  };
}

function makeAsyncMatchers(promise, expectRejection) {
  const run = (fn) => async (...args) => {
    if (expectRejection) {
      let rejected = false;
      let err;
      try {
        await promise;
      } catch (e) {
        rejected = true;
        err = e;
      }
      if (!rejected) {
        assert.fail('Expected promise to reject, but it resolved');
      }
      return makeMatchers(err, false)[fn](...args);
    }
    const val = await promise;
    return makeMatchers(val, false)[fn](...args);
  };
  return {
    toBe: run('toBe'),
    toEqual: run('toEqual'),
    toBeNull: run('toBeNull'),
    toBeUndefined: run('toBeUndefined'),
    toBeDefined: run('toBeDefined'),
    toHaveLength: run('toHaveLength'),
    toContain: run('toContain'),
    toMatchObject: run('toMatchObject'),
    toThrow: run('toThrow')
  };
}

export function expect(actual) {
  return {
    ...makeMatchers(actual, false),
    not: makeMatchers(actual, true),
    rejects: makeAsyncMatchers(actual, true),
    resolves: makeAsyncMatchers(actual, false)
  };
}
