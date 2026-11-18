import contextlib
from copy import deepcopy
import io
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import Mock, patch

from binding import BindingError
from codex_hook_file_fixture import BEGIN, END, child_publish, digest, prepare, publish, reconcile, with_states
from codex_persisted_fixture_hook import main as hook_main
from codex_persisted_hooks_probe import ProjectConfigRPC, project_layer, write_params
from session_command import write_result


class CodexPersistedHookTests(unittest.TestCase):
    def config_client(self, project):
        rpc=ProjectConfigRPC.__new__(ProjectConfigRPC)
        rpc.project=project;rpc.config_file=project/'.codex/config.toml'
        rpc.reviewed_hashes={'owned':{'sha256:'+'a'*64},'guard':{'sha256:'+'b'*64}}
        rpc.disabled_inherited_keys={'inherited'};rpc.guard_key='guard';rpc.guard_hash='sha256:'+'b'*64
        return rpc

    def test_config_rpc_requires_exact_file_version_and_reviewed_hashes(self):
        with tempfile.TemporaryDirectory() as temporary:
            project=Path(temporary);(project/'.codex').mkdir();(project/'.codex/config.toml').write_text('')
            rpc=self.config_client(project)
            states={'owned':{'trusted_hash':'sha256:'+'a'*64},'guard':{'trusted_hash':rpc.guard_hash},'inherited':{'enabled':False}}
            params=write_params(rpc,'version',states)
            rpc.validate_config('config/batchWrite',params)
            for changes in ({'filePath':str(project/'elsewhere')},{'expectedVersion':None},{'expectedVersion':''},
                            {'reloadUserConfig':True},{'edits':[{'keyPath':'model','value':'other','mergeStrategy':'replace'}]}):
                with self.assertRaises(BindingError):rpc.validate_config('config/batchWrite',{**params,**changes})
            for key,state in (('owned',{'trusted_hash':'sha256:'+'c'*64}),('guard',{'trusted_hash':rpc.guard_hash,'enabled':False}),
                              ('inherited',{'enabled':True}),('foreign',{'trusted_hash':'sha256:'+'a'*64})):
                bad=deepcopy(states);bad[key]=state
                with self.assertRaises(BindingError):rpc.validate_config('config/batchWrite',write_params(rpc,'version',bad))

    def test_config_read_and_project_layer_are_strictly_scoped(self):
        with tempfile.TemporaryDirectory() as temporary:
            project=Path(temporary);(project/'.codex').mkdir();(project/'.codex/config.toml').write_text('')
            rpc=self.config_client(project)
            rpc.validate_config('config/read',{'cwd':str(project),'includeLayers':True})
            with self.assertRaises(BindingError):rpc.validate_config('config/read',{'includeLayers':True})
            row={'name':{'type':'project','dotCodexFolder':str(project/'.codex')},'config':{},'version':'v'}
            self.assertEqual(project_layer({'layers':[row]},project),row)
            for rows in ([],[row,row],[{**row,'disabledReason':'untrusted'}],[{**row,'version':''}]):
                with self.assertRaises(BindingError):project_layer({'layers':rows},project)

    def test_owned_state_block_preserves_external_text_and_quotes_keys(self):
        before=b'# user prefix\n[features]\nhooks = true\n'
        states={'/owned/hook.with.dots:0':{'trusted_hash':'sha256:'+'a'*64,'enabled':False}}
        installed=with_states(before,states)+b'# user suffix\n'
        changed=with_states(installed,{})
        self.assertTrue(changed.startswith(before))
        self.assertTrue(changed.endswith(b'# user suffix\n'))
        self.assertIn(b'[hooks.state."/owned/hook.with.dots:0"]',installed)
        for invalid in (BEGIN+BEGIN+END,END+BEGIN,BEGIN,before+END):
            with self.assertRaises(BindingError):with_states(invalid,states)

    def test_stale_publication_and_symlink_preserve_current_file(self):
        with tempfile.TemporaryDirectory() as temporary:
            project=Path(temporary);directory=project/'.codex';directory.mkdir();path=directory/'config.toml'
            path.write_bytes(b'user changed')
            with self.assertRaisesRegex(BindingError,'fixture_config_changed_before_publish'):publish(project,b'before',b'after')
            self.assertEqual(path.read_bytes(),b'user changed')
            target=project/'keep';target.write_bytes(b'keep');path.unlink();path.symlink_to(target)
            with self.assertRaises(BindingError):publish(project,b'keep',b'after')
            self.assertEqual(target.read_bytes(),b'keep')

    def test_change_during_preparation_is_checked_again_before_replace(self):
        with tempfile.TemporaryDirectory() as temporary:
            project=Path(temporary);directory=project/'.codex';directory.mkdir();path=directory/'config.toml';path.write_bytes(b'before')
            def external_change(unused):path.write_bytes(b'new user edit')
            with patch('codex_hook_file_fixture.os.fsync',side_effect=external_change):
                with self.assertRaisesRegex(BindingError,'fixture_config_changed_before_publish'):publish(project,b'before',b'after')
            self.assertEqual(path.read_bytes(),b'new user edit')
            self.assertFalse(list(directory.glob('.wmux-publish-*')))

    def test_journal_reconciliation_never_replays_before_after_or_conflict(self):
        with tempfile.TemporaryDirectory() as temporary:
            root=Path(temporary);project=root/'project';(project/'.codex').mkdir(parents=True)
            path=project/'.codex/config.toml';path.write_bytes(b'before');request=root/'request.json'
            prepare(request,project,b'before',b'after')
            record=json.loads(request.read_text())
            write_result(request.with_suffix('.journal.json'),{key:record[key] for key in ('project','target','before_sha256','after_sha256')})
            for body,outcome in ((b'before','not_applied'),(b'after','committed'),(b'user edit','conflict_preserved')):
                path.write_bytes(body)
                self.assertEqual(reconcile(request),outcome)
                self.assertEqual(path.read_bytes(),body)
            request.with_suffix('.journal.json').write_text('{}')
            with self.assertRaisesRegex(BindingError,'fixture_publish_journal_mismatch'):reconcile(request)

    def test_successful_child_publish_records_ack_and_matching_digest(self):
        with tempfile.TemporaryDirectory() as temporary:
            root=Path(temporary);project=root/'project';(project/'.codex').mkdir(parents=True)
            path=project/'.codex/config.toml';path.write_bytes(b'before');request=root/'request.json'
            prepare(request,project,b'before',b'after');child_publish(request)
            self.assertEqual(path.read_bytes(),b'after');self.assertEqual(reconcile(request),'committed')
            self.assertEqual(json.loads(request.with_suffix('.ack.json').read_text()),{'published':True})
            self.assertEqual(json.loads(request.read_text())['after_sha256'],digest(path.read_bytes()))

    def test_stable_owner_file_guard_blocks_on_missing_metadata(self):
        output=io.StringIO()
        argv=['hook','--project','/owned','--owner-file','/missing','--output','/unused','--role','guard']
        with patch('sys.argv',argv),patch('sys.stdin',Mock(buffer=Mock(read=Mock(return_value=b'{}')))), \
                patch('codex_persisted_fixture_hook.read_private',side_effect=OSError()), \
                patch('codex_persisted_fixture_hook.append_event'),contextlib.redirect_stdout(output):
            self.assertEqual(hook_main(),0)
        self.assertEqual(json.loads(output.getvalue())['decision'],'block')


if __name__=='__main__':unittest.main()
