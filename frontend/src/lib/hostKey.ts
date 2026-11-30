import { CancellablePromise } from "@wailsio/runtime";
import { shallowRef } from "vue";
import { ConnectionsService } from "../../bindings/lotustab/internal/app";

/** Cause of a call that needs the user to accept an SSH server key (tunnel.HostKeyError). */
export type HostKeyIssue = {
  code: "ssh_host_key_unknown" | "ssh_host_key_mismatch";
  address: string;
  /** Jump host the server was reached through, or empty. */
  via: string;
  keyType: string;
  fingerprint: string;
  knownFingerprints: string[];
};

type Prompt = {
  issue: HostKeyIssue;
  answer: (accept: boolean) => void;
  result: Promise<boolean>;
};

/** Prompts waiting for the user; the first one is on screen. */
export const hostKeyPrompts = shallowRef<Prompt[]>([]);

function issueFrom(err: unknown): HostKeyIssue | null {
  const cause = (err as { cause?: Partial<HostKeyIssue> } | null)?.cause;
  return cause?.code === "ssh_host_key_unknown" || cause?.code === "ssh_host_key_mismatch"
    ? (cause as HostKeyIssue)
    : null;
}

/** Asks once per server key, however many calls are waiting for it. */
function ask(issue: HostKeyIssue): Promise<boolean> {
  const same = hostKeyPrompts.value.find(
    (p) =>
      p.issue.address === issue.address &&
      p.issue.via === issue.via &&
      p.issue.fingerprint === issue.fingerprint,
  );
  if (same) {
    return same.result;
  }
  let resolve!: (accept: boolean) => void;
  const result = new Promise<boolean>((done) => {
    resolve = done;
  });
  const prompt: Prompt = {
    issue,
    result,
    answer: (accept) => {
      hostKeyPrompts.value = hostKeyPrompts.value.filter((p) => p !== prompt);
      // Trust before resolving so that every waiting call retries against the new key.
      const trusted = accept
        ? ConnectionsService.TrustHostKey(issue.address, issue.via, issue.fingerprint)
        : Promise.resolve();
      trusted.then(
        () => resolve(accept),
        () => resolve(false),
      );
    },
  };
  hostKeyPrompts.value = [...hostKeyPrompts.value, prompt];
  return result;
}

/**
 * Wraps a binding so an unknown or changed SSH host key opens a dialog.
 * With retry the call runs again once the user accepts the key. Use retry only
 * for calls that are safe to repeat.
 */
export function guardHostKey<A extends unknown[], R>(
  call: (...args: A) => CancellablePromise<R>,
  { retry }: { retry: boolean },
): (...args: A) => CancellablePromise<R> {
  return (...args: A) => {
    let current: CancellablePromise<R> | undefined;
    let canceled = false;
    return new CancellablePromise<R>(
      (resolve, reject) => {
        const attempt = () => {
          current = call(...args);
          current.then(resolve, async (err: unknown) => {
            const issue = canceled ? null : issueFrom(err);
            // A jump host and its target can each ask, so a retry may ask again.
            const accepted = issue ? await ask(issue) : false;
            // cancel() has already rejected the outer promise; rejecting again would go unhandled.
            if (canceled) {
              return;
            }
            if (accepted && retry) {
              attempt();
              return;
            }
            reject(err);
          });
        };
        attempt();
      },
      () => {
        canceled = true;
        void current?.cancel();
      },
    );
  };
}
