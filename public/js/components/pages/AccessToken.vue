<script>
import format_duration from "../../util/format_duration.js";
import { get_privs } from "../../service/login.js";
import { has_feature } from "../../service/features.js";
import { generate_token } from "../../api/token.js";

import DefaultLayout from "../layouts/DefaultLayout.vue";
import { START } from "../../util/breadcrumbs.js";

export default {
    components: {
        "default-layout": DefaultLayout
    },
    data: function() {
        return {
            breadcrumb: [START, {
                name: `Access tokens`,
                icon: "key",
                link: `/token`
            }],
            expiry: new Date(Date.now() + (3600*1000*24*30)),
            privs: get_privs(),
            selected_privs: [],
            copy_success: false,
            token: "",
            base_url: window.location.href.split("#")[0]
        };
    },
    watch: {
        expiry: "clear_token",
        selected_privs: "clear_token",
    },
    computed: {
        all_selected: function() {
            return this.privs.length > 0 && this.selected_privs.length == this.privs.length;
        }
    },
    methods: {
        format_duration,
        has_feature,
        toggle_all_privs: function() {
            this.selected_privs = this.all_selected ? [] : [...this.privs];
        },
        clear_token: function() {
            this.token = "";
            this.copy_success = false;
        },
        generate_token: async function() {
            this.copy_success = false;
            this.token = "";
            this.token = await generate_token(+this.expiry, this.selected_privs);
        },
        copy: async function() {
            await navigator.clipboard.writeText(this.token);
            this.copy_success = true;
        }
    }
};
</script>

<template>
          <default-layout title="Access tokens" icon="key" :breadcrumb="breadcrumb">
              <table class="table table-striped table-condensed">
                  <tbody>
                      <tr>
                          <td>Expiration date</td>
                          <td>
                              <vue-datepicker v-model="expiry" auto-apply :min-date="new Date()"/>
                          </td>
                      </tr>
                      <tr>
                          <td>Expires in</td>
                          <td>{{format_duration((expiry - Date.now())/1000)}}</td>
                      </tr>
                      <tr>
                          <td>Privileges</td>
                          <td>
                              <button type="button" class="btn btn-sm btn-outline-warning mb-2" v-on:click="toggle_all_privs">
                                  <i class="fa fa-triangle-exclamation"></i>
                                  {{all_selected ? "Clear all" : "All privs"}}
                              </button>
                              <div class="alert alert-warning" v-if="all_selected">
                                  <i class="fa fa-triangle-exclamation"></i>
                                  <b>This token will have all of your current privileges.</b>
                                  Anyone who has it can act as you through the API until it expires.
                                  It can't be revoked individually, and removing privileges from your
                                  account does not affect it. Only select what you need and
                                  choose a short expiration.
                              </div>
                              <div class="form-check" v-for="priv in privs" :key="priv">
                                  <input class="form-check-input" type="checkbox" :id="'priv-' + priv" :value="priv" v-model="selected_privs">
                                  <label class="form-check-label" :for="'priv-' + priv">
                                      {{priv}}
                                  </label>
                              </div>
                          </td>
                      </tr>
                  </tbody>
              </table>

              <button class="btn btn-primary w-100" v-on:click="generate_token" :disabled="selected_privs.length == 0">
                  <i class="fa fa-key"></i>
                  Generate token
              </button>
              <div class="form-floating">
                  <textarea class="form-control" disabled v-model="token"></textarea>
                  <label>Access token</label>
              </div>
              <button class="btn btn-secondary w-100" :disabled="!token" v-on:click="copy">
                  <i class="fa fa-clipboard"></i>
                  Copy to clipboard
                  <i class="fa fa-check" style="color: green;" v-if="copy_success"></i>
              </button>

              <hr>

              <h4>Api examples with cURL</h4>

              <h5 class="text-muted">Execute chatcommand</h5>

              <pre>
  curl -H "Authorization: Bearer ${TOKEN}" --data '{"command":"status"}' {{base_url}}api/bridge/execute_chatcommand
              </pre>

              <h5 class="text-muted">Execute lua command (with "server" priv only)</h5>

              <pre>
  curl -H "Authorization: Bearer ${TOKEN}" --data '{"code":"return core.features"}' {{base_url}}api/bridge/lua
              </pre>

              <template v-if="has_feature('mcp')">
                  <h4>MCP server</h4>

                  <p>
                      Streamable HTTP endpoint for AI assistants, the available tools depend on the privileges of the token.
                  </p>

                  <h5 class="text-muted">URL</h5>

                  <pre>
  {{base_url}}api/mcp
                  </pre>

                  <h5 class="text-muted">Add to Claude Code</h5>

                  <pre>
  claude mcp add --transport http mtui {{base_url}}api/mcp --header "Authorization: Bearer ${TOKEN}"
                  </pre>
              </template>
          </default-layout>
</template>
