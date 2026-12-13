// Opt-in on a runner with a usable system keyring. Never seed a real profile.
import assert from "node:assert/strict";
import { randomUUID } from "node:crypto";
import { existsSync, mkdirSync, readFileSync, readdirSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { waitForSmokeCondition } from "./smoke-poll.mjs";

export function seedLegacyTeamSlots(home) {
  const directory = join(home,"team-secret-slots");
  const team = join(home,"team");
  mkdirSync(directory,{mode:0o700});
  mkdirSync(team,{mode:0o700});
  const now = new Date().toISOString();
  const values = [randomUUID(),randomUUID(),randomUUID()];
  const legacy = values.slice(0,2).map(value=>{
    const slot = "ts-"+randomUUID().replaceAll("-","");
    writeFileSync(join(directory,slot),value,{mode:0o600,flag:"wx"});
    return slot;
  });
  writeFileSync(join(team,"secrets.json"),JSON.stringify({
    schemaVersion:1,revision:1,secrets:[{name:"MIGRATED",purpose:"test",agents:[],slot:legacy[0],updatedAt:now}],
    retired:[{name:"MIGRATED",slot:legacy[1],at:now}],requests:[],receipts:[],
  }),{mode:0o600,flag:"wx"});
  return {
    values,
    async verifyMigration(invoke,record) {
      const before = await invoke("GetTeamSecrets");
      assert.equal(before.legacyCount,2);
      const status = await invoke("CheckTeamSecretStorage");
      assert.equal(status.status,"ready","system storage must be unlocked to qualify this backend");
      const backends = {darwin:["keychain"],win32:["dpapi"],linux:["secret_service","kwallet"]};
      assert.ok(backends[process.platform].includes(status.backend));
      const write = async changes=>{
        const view = await invoke("GetTeamSecrets");
        const result = await invoke("SaveTeamSecret",[{expectedRevision:view.revision,expectedRosterRevision:view.rosterRevision,
          requestId:randomUUID(),agents:[],...changes}]);
        assert.equal(result.outcome,"applied",result.reason);
        assert.ok(!values.some(value=>JSON.stringify(result).includes(value)));
      };
      await write({operation:"migrate",confirmMigration:true});
      await waitForSmokeCondition(async()=>!(await invoke("GetTeamSecrets")).pendingMigration);
      assert.ok(legacy.every(slot=>!existsSync(join(directory,slot))));
      await write({operation:"save",storage:"system",name:"PROTECTED",purpose:"test",value:values[2]});
      const files = readdirSync(directory).filter(name=>name.startsWith("tp-"));
      assert.equal(files.length,3);
      assert.ok(readFileSync(join(directory,"protected-key-v1")).length>0);
      record(status.backend+" protects a new secret and verified migration of active and retired plaintext");
    },
    async verifyRestart(invoke,record) {
      const result = await invoke("CheckTeamSecretStorage");
      assert.equal(result.status,"ready");
      const view = await invoke("GetTeamSecrets");
      assert.equal(view.retiredCount,1);
      assert.equal(view.legacyCount??0,0);
      assert.deepEqual(view.secrets.map(s=>s.name).sort(),["MIGRATED","PROTECTED"]);
      assert.ok(view.secrets.every(s=>s.storage==="system"));
      assert.ok(!values.some(value=>JSON.stringify(view).includes(value)));
      record("new and migrated values authenticate after restart without exposing plaintext");
      const book = JSON.parse(readFileSync(join(team,"secrets.json"),"utf8"));
      const slot = book.retired[0].slot;
      assert.match(slot,/^tp-[0-9a-f]{32}$/);
      const path = join(directory,slot);
      const original = readFileSync(path);
      const damaged = Buffer.from(original);
      damaged[damaged.length-1] ^= 1;
      try {
        writeFileSync(path,damaged);
        assert.equal((await invoke("CheckTeamSecretStorage")).status,"damaged");
        assert.equal((await invoke("GetTeamSecrets")).revision,view.revision);
      } finally {
        writeFileSync(path,original);
      }
      assert.equal((await invoke("CheckTeamSecretStorage")).status,"ready");
      record("tampering with retired ciphertext is detected and restoring the original file recovers masking");
    },
  };
}
